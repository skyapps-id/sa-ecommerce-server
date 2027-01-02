package container_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/payment/sandbox"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

// The whole store at once, on a real, throwaway database: see
// TEST_DATABASE_URL in the finance tests.

var ctx = context.Background()

type shop struct {
	t        *testing.T
	db       *gorm.DB
	c        *container.Container
	hq       string
	online   string
	storage  string
	unit     string
	admin    string
	variants []string
}

func openShop(t *testing.T) *shop {
	t.Helper()
	return openShopWith(t, func(*config.Config) {})
}

// openShopWith changes the settings before the store opens.
func openShopWith(t *testing.T, change func(*config.Config)) *shop {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	root, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "busy_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
	if _, err := root.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := driver.NewPostgresDB(u.String(), "silent")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() {
		_ = sqlDB.Close()
		if _, err := root.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Log(err)
		}
		_ = root.Close()
	})
	m := migration.NewMigrator(sqlDB)
	migration.RegisterAll(m)
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{PublicURL: "http://localhost:8080", FrontURL: "http://localhost:5173"}
	cfg.Payment.Provider, cfg.Shipping.Provider = "sandbox", "sandbox"
	cfg.Mail.Provider = "sandbox"
	cfg.Payment.SandboxSecret, cfg.Shipping.SandboxSecret = "test", "test"
	cfg.Order.TokenSecret = strings.Repeat("x", 32)
	change(cfg)
	c, err := container.New(cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	s := &shop{t: t, db: db, c: c, storage: utils.NewID(), admin: utils.NewID()}
	s.get(&s.hq, "SELECT id FROM branches WHERE is_hq")
	s.get(&s.online, "SELECT id FROM warehouses WHERE is_online")
	s.get(&s.unit, "SELECT id FROM units_of_measure WHERE code = 'PCS'")
	s.exec(`INSERT INTO branch_shipping (branch_id, pickup) VALUES (?, '{"enabled": true, "address": "Toko"}')`, s.hq)
	s.exec("INSERT INTO admins (id, email, name, password_hash) VALUES (?, 'a@b.c', 'Admin', 'x')", s.admin)
	s.exec("INSERT INTO warehouses (id, branch_id, code, name) VALUES (?, (SELECT id FROM branches WHERE is_hq), 'BLK', 'Belakang')", s.storage)
	category := utils.NewID()
	s.exec("INSERT INTO categories (id, name, slug) VALUES (?, 'Dapur', 'dapur')", category)
	for i := range 5 {
		product, variant := utils.NewID(), utils.NewID()
		s.exec("INSERT INTO products (id, name, slug, category_id, status) VALUES (?, ?, ?, ?, 'active')",
			product, fmt.Sprint("Barang ", i), product, category)
		s.exec(`INSERT INTO product_variants (id, product_id, sku, price, weight_gram, uom_id) VALUES (?, ?, ?, 10000, 100, ?)`,
			variant, product, fmt.Sprint("SKU-", i), s.unit)
		s.variants = append(s.variants, variant)
	}
	// One comes in batches, so transfers bring batches new to a warehouse.
	s.exec("UPDATE products SET is_lot_tracked = true WHERE id = (SELECT product_id FROM product_variants WHERE id = ?)", s.variants[2])
	for _, wh := range []string{s.online, s.storage} {
		if err := s.adjust(wh, 5000, entity.ReasonFound); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (s *shop) exec(q string, args ...any) {
	s.t.Helper()
	if err := s.db.Exec(q, args...).Error; err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) get(dest any, q string, args ...any) {
	s.t.Helper()
	if err := s.db.Raw(q, args...).Row().Scan(dest); err != nil {
		s.t.Fatal(err)
	}
}

// mixed is every variant in no particular order, as shoppers and staff enter them.
func (s *shop) mixed(qty int64) []entity.StockLineInput {
	lines := make([]entity.StockLineInput, len(s.variants))
	cost := decimal.NewFromInt(7000)
	for i, j := range rand.Perm(len(s.variants)) {
		lines[i] = entity.StockLineInput{VariantID: s.variants[j], UnitID: s.unit, Qty: decimal.NewFromInt(qty), UnitCost: &cost}
		if j == 2 {
			expiry := clock.Today().AddDate(0, rand.Intn(3)+1, 0)
			lines[i].BatchCode, lines[i].ExpiryDate = utils.NewID()[:23], &expiry
		}
	}
	return lines
}

func (s *shop) adjust(warehouse string, qty int64, reason entity.AdjustmentReason) error {
	lines := s.mixed(qty)
	for i := range lines {
		lines[i].Reason = reason
	}
	d, err := s.c.StockDocUsecase.SaveAdjustment(ctx, s.admin, "", entity.AdjustmentInput{WarehouseID: warehouse, Lines: lines})
	if err == nil {
		_, err = s.c.StockDocUsecase.PostAdjustment(ctx, s.admin, d.ID)
	}
	return err
}

// recount finds one piece more of some variants and one less of the others.
func (s *shop) recount(warehouse string) error {
	lines := s.mixed(1)
	for i := range lines {
		lines[i].Reason = entity.ReasonFound
		if i%2 == 0 {
			lines[i].Reason, lines[i].UnitCost = entity.ReasonDamage, nil
			lines[i].BatchCode, lines[i].ExpiryDate = "", nil
		}
	}
	d, err := s.c.StockDocUsecase.SaveAdjustment(ctx, s.admin, "", entity.AdjustmentInput{WarehouseID: warehouse, Lines: lines})
	if err == nil {
		_, err = s.c.StockDocUsecase.PostAdjustment(ctx, s.admin, d.ID)
	}
	return err
}

func (s *shop) transfer(from, to string) error {
	lines := s.mixed(1)
	for i := range lines {
		lines[i].UnitCost, lines[i].BatchCode, lines[i].ExpiryDate = nil, "", nil
	}
	d, err := s.c.StockDocUsecase.SaveTransfer(ctx, s.admin, "", entity.TransferInput{SourceID: from, DestID: to, Lines: lines})
	if err == nil {
		_, err = s.c.StockDocUsecase.PostTransfer(ctx, s.admin, d.ID)
	}
	return err
}

// ships is one parcel from the head office.
func (s *shop) ships(courier, service string) []usecase.ShipmentChoice {
	return []usecase.ShipmentChoice{{BranchID: s.hq, CourierCode: courier, ServiceCode: service}}
}

func (s *shop) order() (*usecase.PlacedOrder, error) {
	owner := usecase.CartOwner{}
	total := decimal.Zero
	for _, j := range rand.Perm(len(s.variants))[:3] {
		v, err := s.c.CartUsecase.AddItem(ctx, owner, s.variants[j], 1)
		if err != nil {
			return nil, err
		}
		if v.Token != "" {
			owner.Token = v.Token
		}
		total = total.Add(decimal.NewFromInt(10000))
	}
	return s.c.OrderUsecase.Place(ctx, usecase.CheckoutInput{Owner: owner, ContactName: "Budi", Email: "budi@mail.test",
		Phone: "081234567890", Shipments: s.ships(entity.CourierPickup, "PICKUP"), ExpectedTotal: total,
		IdempotencyKey: utils.NewID(), PaymentMethod: "SANDBOX_QRIS"})
}

func (s *shop) pay(o *entity.Order) error {
	n, err := s.c.PaymentSandbox.Notify(sandbox.Body{InvoiceNo: o.OrderNo + "-P1", Status: "paid",
		Amount: o.Total.String(), Method: "SANDBOX_QRIS"})
	if err != nil {
		return err
	}
	return s.c.OrderUsecase.HandlePaymentNotification(ctx, "sandbox", n)
}

// raced accepts the answers a shopper may get when something else was first.
func raced(err error) error {
	var ae *apperror.AppError
	if errors.As(err, &ae) && ae.BizCode == apperror.OrderInvalidTransition {
		return nil
	}
	return err
}

// Checkouts, payments, expiry, cancellations and stock documents share stock,
// totals and counters. None may wait for another in a circle: PostgreSQL
// counts every deadlock it had to break, also those a retry hid.
func TestBusyStoreNeverDeadlocks(t *testing.T) {
	s := openShop(t)
	if d, _ := s.db.DB(); d != nil {
		// The other packages' tests share the server's 100 connections.
		d.SetMaxOpenConns(25)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	run := func(times int, job func(i int) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := range times {
				if err := job(i); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	const each = 12
	for range 16 {
		run(each, func(i int) error {
			placed, err := s.order()
			if err != nil {
				return fmt.Errorf("place: %w", err)
			}
			o, access := placed.Order, usecase.OrderAccess{Token: placed.AccessToken}
			var both sync.WaitGroup
			race := func(jobs ...func() error) {
				for _, job := range jobs {
					both.Add(1)
					go func() {
						defer both.Done()
						if err := job(); err != nil {
							t.Error(err)
						}
					}()
				}
				both.Wait()
			}
			pay := func() error { return s.pay(o) }
			cancel := func() error {
				_, err := s.c.OrderUsecase.Cancel(ctx, o.OrderNo, access, usecase.CancelInput{Reason: "Salah pesan", RefundAccount: &usecase.RefundAccountInput{
					BankCode: "014", AccountNumber: "1234567890", AccountHolder: "Budi"}})
				return raced(err)
			}
			switch i % 4 {
			case 0: // paid
				race(pay, pay)
			case 1: // paid the moment it expires
				if err := s.db.Exec("UPDATE orders SET expires_at = now() - interval '1 minute' WHERE id = ?", o.ID).Error; err != nil {
					return err
				}
				race(pay, func() error { _, err := s.c.OrderUsecase.ExpireDue(ctx); return err })
			case 2: // paid while the shopper cancels
				race(pay, cancel)
			case 3: // a new code while the old one is paid, then cancelled and restocked
				race(pay, func() error {
					_, err := s.c.OrderUsecase.Pay(ctx, o.OrderNo, access, "SANDBOX_VA_BCA", "id")
					return raced(err)
				})
				_, err := s.c.OrderUsecase.AdminCancel(ctx, o.OrderNo, s.admin, usecase.AdminCancelInput{Reason: "Stok rusak", Restock: true})
				return raced(err)
			}
			return nil
		})
	}
	till := s.account("LACI", entity.CashTypeCash)
	for range 4 {
		run(each, func(i int) error {
			in := s.sale(till, 10000, 1)
			for _, j := range rand.Perm(len(s.variants))[:3] {
				in.Lines = append(in.Lines, s.sale(till, 10000, 1, s.variants[j]).Lines...)
			}
			d, err := s.sell(in)
			if err != nil {
				return fmt.Errorf("sell: %w", err)
			}
			if i%2 == 0 {
				_, err = s.c.StoreSaleUsecase.Void(ctx, s.admin, d.ID, "Salah")
				return err
			}
			r := entity.StoreSaleReturnInput{ClientID: utils.NewID(), CashAccountID: till, Reason: "Batal"}
			for _, l := range d.Lines {
				r.Lines = append(r.Lines, entity.StoreSaleReturnLineInput{SaleLineID: l.ID, Qty: l.Qty, Restock: true})
			}
			_, err = s.c.StoreSaleUsecase.Return(ctx, s.admin, d.ID, r)
			return err
		})
	}
	for range 2 {
		run(each, func(int) error { return s.recount(s.storage) })
		run(each, func(int) error { return s.recount(s.online) })
		run(each, func(int) error { return s.transfer(s.storage, s.online) })
		run(each, func(int) error { return s.transfer(s.online, s.storage) })
	}
	close(start)
	wg.Wait()

	var deadlocks int
	s.exec("SELECT pg_stat_force_next_flush()")
	s.get(&deadlocks, "SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()")
	if deadlocks != 0 {
		t.Errorf("%d deadlocks", deadlocks)
	}
	for what, q := range map[string]string{
		"holds more or less than its orders": `SELECT count(*) FROM stock_balances b WHERE qty_reserved <>
			COALESCE((SELECT sum(qty_base) FROM order_item_allocations a WHERE a.variant_id = b.variant_id AND a.warehouse_id = b.warehouse_id AND a.batch_id IS NOT DISTINCT FROM b.batch_id), 0)`,
		"does not match its movements": `SELECT count(*) FROM stock_balances b WHERE qty_on_hand <>
			COALESCE((SELECT sum(qty_base) FROM stock_movements m WHERE m.variant_id = b.variant_id AND m.warehouse_id = b.warehouse_id AND m.batch_id IS NOT DISTINCT FROM b.batch_id), 0)`,
		"does not match its total": `SELECT count(*) FROM stock_variant_totals t CROSS JOIN LATERAL (
			SELECT sum(qty_on_hand) AS h, sum(qty_reserved) AS r FROM stock_balances b WHERE b.variant_id = t.variant_id
			AND (b.warehouse_id = t.scope_id OR t.scope_id = '00000000-0000-0000-0000-000000000000')) x
			WHERE on_hand <> h OR reserved <> r`,
		"orders are miscounted": `SELECT count(*) FROM (SELECT status, sum(n) AS n, sum(refund) AS r FROM order_status_counts GROUP BY 1) c
			CROSS JOIN LATERAL (SELECT count(*) AS n2, count(*) FILTER (WHERE needs_refund) AS r2 FROM orders o WHERE o.status = c.status) x
			WHERE n <> n2 OR r <> r2`,
	} {
		var n int
		s.get(&n, q)
		if n != 0 {
			t.Errorf("%d: %s", n, what)
		}
	}
}
