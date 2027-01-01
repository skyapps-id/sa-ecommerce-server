package container_test

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/backup/pgdump"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

// These also need PostgreSQL's tools: TEST_PG_CONTAINER names the container
// with the test database in it.

type keeper struct {
	*shop
	cfg   *config.Config
	by    usecase.DataActor
	bank  string
	image string
}

const ownerPassword = "rahasia-pemilik-1"

func openKeeper(t *testing.T) *keeper {
	t.Helper()
	tools := os.Getenv("TEST_PG_CONTAINER")
	if tools == "" {
		t.Skip("TEST_PG_CONTAINER is not set")
	}
	k := &keeper{shop: openShop(t)}
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{PublicURL: "http://localhost:8080", FrontURL: "http://localhost:5173"}
	cfg.Payment.Provider, cfg.Shipping.Provider, cfg.Mail.Provider = "sandbox", "sandbox", "sandbox"
	cfg.Payment.SandboxSecret, cfg.Shipping.SandboxSecret = "test", "test"
	cfg.Order.TokenSecret = strings.Repeat("x", 32)
	cfg.DB.Host, cfg.DB.Port, cfg.DB.User, cfg.DB.SSLMode = u.Hostname(), u.Port(), u.User.Username(), "disable"
	cfg.DB.Password, _ = u.User.Password()
	k.get(&cfg.DB.Name, "SELECT current_database()")
	cfg.Session.AdminTTL = time.Hour
	root := t.TempDir()
	cfg.Backup.Dir, cfg.Backup.Container, cfg.Backup.KeepDaily = filepath.Join(root, "backups"), tools, 14
	cfg.Upload.Dir = filepath.Join(root, "uploads")
	if k.c, err = container.New(cfg, k.db); err != nil {
		t.Fatal(err)
	}
	k.cfg = cfg

	owner, err := k.c.AuthUsecase.CreateAdmin(ctx, "owner@toko.test", "Pemilik", ownerPassword)
	k.must(err)
	_, token, err := k.c.AuthUsecase.AdminLogin(ctx, "owner@toko.test", ownerPassword, entity.Client{})
	k.must(err)
	auth, err := k.c.AuthUsecase.AdminAuthenticate(ctx, token.Token)
	k.must(err)
	k.by = usecase.DataActor{ID: owner.ID, Name: owner.Name, SessionID: auth.Session.ID}

	k.exec(`INSERT INTO store_settings (key, value) VALUES ('store', '{"name": "Toko Uji"}')
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`)
	k.image = filepath.Join(cfg.Upload.Dir, "products", "a.png")
	k.must(os.MkdirAll(filepath.Dir(k.image), 0o755))
	k.must(os.WriteFile(k.image, []byte("gambar"), 0o644))

	// Something of everything: a bank below zero and switched off, a FIFO
	// product with two layers, orders on their way, books that run.
	bank, err := k.c.CashUsecase.SaveAccount(ctx, owner.ID, "", entity.CashAccountInput{Code: "BCA", Name: "BCA", Type: entity.CashTypeBank,
		Opening: decimal.NewFromInt(250000)})
	k.must(err)
	k.bank = bank.ID
	k.exec("UPDATE products SET cost_method = 'fifo' WHERE id = (SELECT product_id FROM product_variants WHERE id = ?)", k.variants[1])
	k.exec(`INSERT INTO stock_cost_layers (id, variant_id, warehouse_id, receipt_movement_id, unit_cost, qty_remaining, received_at)
		SELECT gen_random_uuid(), variant_id, warehouse_id, id, unit_cost, qty_base, occurred_at FROM stock_movements WHERE variant_id = ?`, k.variants[1])
	for i, cost := range []int64{8000, 9000} {
		c := decimal.NewFromInt(cost)
		d, err := k.c.StockDocUsecase.SaveAdjustment(ctx, owner.ID, "", entity.AdjustmentInput{WarehouseID: k.online,
			Lines: []entity.StockLineInput{{VariantID: k.variants[1], UnitID: k.unit, Qty: decimal.NewFromInt(int64(3 + i)),
				UnitCost: &c, Reason: entity.ReasonFound}}})
		k.must(err)
		_, err = k.c.StockDocUsecase.PostAdjustment(ctx, owner.ID, d.ID)
		k.must(err)
	}
	k.exec("UPDATE ledger_state SET start_date = (now() AT TIME ZONE 'Asia/Jakarta')::date")
	k.books()
	for range 3 {
		placed, err := k.order()
		k.must(err)
		k.must(k.pay(placed.Order))
	}
	_, err = k.order()
	k.must(err)
	k.exec("UPDATE cash_accounts SET is_active = false, balance = -50000 WHERE id = ?", k.bank)
	k.exec("UPDATE warehouses SET is_active = false WHERE id = ?", k.storage)
	k.books()
	return k
}

func (k *keeper) must(err error) {
	k.t.Helper()
	if err != nil {
		k.t.Fatal(err)
	}
}

func (k *keeper) books() {
	k.t.Helper()
	for {
		_, more, err := k.c.LedgerUsecase.Sync(ctx)
		if k.must(err); !more {
			return
		}
	}
}

func (k *keeper) count(q string, args ...any) int {
	k.t.Helper()
	var n int
	k.get(&n, q, args...)
	return n
}

func (k *keeper) text(q string) string {
	k.t.Helper()
	var s string
	k.get(&s, q)
	return s
}

func (k *keeper) purge(opts entity.PurgeOptions) *entity.DataJob {
	k.t.Helper()
	_, err := k.c.MaintenanceUsecase.StartPurge(ctx, k.by, usecase.PurgeInput{PurgeOptions: opts, Password: ownerPassword, StoreName: "Toko Uji"})
	k.must(err)
	return k.wait()
}

func (k *keeper) wait() *entity.DataJob {
	k.t.Helper()
	for range 600 {
		if j := k.c.MaintenanceUsecase.Job(); j.Status != entity.DataJobRunning {
			return j
		}
		time.Sleep(50 * time.Millisecond)
	}
	k.t.Fatal("the job does not end")
	return nil
}

// Quantity, cost and layers per place, without what orders held. Costs are
// compared to the sen: a FIFO average is worked out again from its layers.
const stockState = `SELECT COALESCE(string_agg(concat_ws(' ', warehouse_id, variant_id, batch_id, qty_on_hand, round(avg_cost, 2)), ',' ORDER BY warehouse_id, variant_id, batch_id), '') FROM stock_balances WHERE qty_on_hand > 0`
const layerState = `SELECT COALESCE(string_agg(concat_ws(' ', warehouse_id, variant_id, qty_remaining, unit_cost), ',' ORDER BY warehouse_id, received_at, id), '') FROM stock_cost_layers WHERE qty_remaining > 0`

func TestPurgeTransactions(t *testing.T) {
	k := openKeeper(t)
	// Given away, so the money stays as it was.
	gift, err := k.sell(k.sale(k.account("LACI", entity.CashTypeCash), 0, 1, k.variants[0]))
	k.must(err)
	_, err = k.c.StoreSaleUsecase.Return(ctx, k.admin, gift.ID, entity.StoreSaleReturnInput{ClientID: utils.NewID(), CashAccountID: gift.CashAccountID,
		Reason: "Batal", Lines: []entity.StoreSaleReturnLineInput{{SaleLineID: gift.Lines[0].ID, Qty: gift.Lines[0].Qty, Restock: true}}})
	k.must(err)
	stock, layers := k.text(stockState), k.text(layerState)
	products, users := k.count("SELECT count(*) FROM products"), k.count("SELECT count(*) FROM admins")
	k.exec("UPDATE document_sequences SET last_number = 77")

	p, err := k.c.MaintenanceUsecase.PreviewPurge(ctx)
	k.must(err)
	if p.OpenOrders != 3 || !p.Bookkeeping || len(p.Cash) != 1 || p.StockCells == 0 {
		t.Fatalf("preview = %+v", p)
	}
	j := k.purge(entity.PurgeOptions{Scope: entity.PurgeTransactions, KeepStock: true, KeepCash: true, ResetNumbers: true})
	if j.Status != entity.DataJobDone || j.Backup == "" {
		t.Fatalf("job = %+v", j)
	}
	if n := k.count("SELECT (SELECT count(*) FROM orders) + (SELECT count(*) FROM payments) + (SELECT count(*) FROM carts) + (SELECT count(*) FROM store_sales) + (SELECT count(*) FROM store_sale_returns) + (SELECT count(*) FROM ledger_journals)"); n != 0 {
		t.Errorf("%d transactions left", n)
	}
	if k.count("SELECT count(*) FROM products") != products || k.count("SELECT count(*) FROM admins") != users {
		t.Error("master data is gone")
	}
	if got := k.text(stockState); got != stock {
		t.Errorf("stock\n%s\nwas\n%s", got, stock)
	}
	if got := k.text(layerState); got != layers || layers == "" {
		t.Errorf("layers\n%s\nwere\n%s", got, layers)
	}
	if n := k.count("SELECT count(*) FROM stock_balances WHERE qty_reserved <> 0"); n != 0 {
		t.Errorf("%d places still hold stock for orders", n)
	}
	if n := k.count("SELECT balance::int FROM cash_accounts WHERE id = ?", k.bank); n != -50000 {
		t.Errorf("bank = %d", n)
	}
	if n := k.count("SELECT max(last_number) FROM document_sequences WHERE doc_type = 'STOCK_ADJUSTMENT'"); n != 2 {
		t.Errorf("adjustments number from %d", n)
	}

	// The books start again, with what is there.
	k.books()
	if n := k.count("SELECT count(*) FROM ledger_journals"); n != 1 {
		t.Fatalf("%d journals", n)
	}
	if n := k.count(`SELECT round(sum(l.debit - l.credit) - (SELECT sum(value) FROM stock_variant_totals WHERE scope_id = '00000000-0000-0000-0000-000000000000'))::int
		FROM ledger_lines l JOIN ledger_accounts a ON a.id = l.account_id WHERE a.system_key = 'inventory'`); n != 0 {
		t.Errorf("inventory is off by %d", n)
	}
	// And the store sells on.
	placed, err := k.order()
	k.must(err)
	k.must(k.pay(placed.Order))
	k.books()
	if n := k.count("SELECT count(*) FROM audit_logs WHERE action = 'data.purge'"); n != 1 {
		t.Errorf("%d lines in the audit log", n)
	}

	// Once more, from zero, with the numbers going on.
	k.exec("UPDATE document_sequences SET last_number = 77")
	if j = k.purge(entity.PurgeOptions{Scope: entity.PurgeTransactions}); j.Status != entity.DataJobDone {
		t.Fatalf("job = %+v", j)
	}
	if n := k.count("SELECT (SELECT count(*) FROM stock_balances) + (SELECT count(*) FROM stock_batches) + (SELECT count(*) FROM cash_account_entries)"); n != 0 {
		t.Errorf("%d balances left", n)
	}
	if n := k.count("SELECT max(last_number) FROM document_sequences"); n != 77 {
		t.Errorf("numbers went back to %d", n)
	}
	if n := k.count("SELECT count(*) FROM cash_accounts WHERE balance <> 0"); n != 0 {
		t.Error("money left")
	}
}

func TestWipeAllAndRestore(t *testing.T) {
	k := openKeeper(t)
	stock, orders := k.text(stockState), k.count("SELECT count(*) FROM orders")
	k.exec("INSERT INTO audit_logs (id, occurred_at, actor, admin_id, action, entity) VALUES (?, now(), 'Admin', ?, 'order.ship', 'order')", utils.NewID(), k.admin)
	k.exec("INSERT INTO roles (id, name, permissions) VALUES (?, 'Kasir', '[]')", utils.NewID())

	_, err := k.c.BranchUsecase.Save(ctx, "", entity.Branch{Code: "BDG", Name: "Bandung"})
	k.must(err)

	j := k.purge(entity.PurgeOptions{Scope: entity.PurgeAll})
	if j.Status != entity.DataJobDone {
		t.Fatalf("job = %+v", j)
	}
	// Exactly a new store, but for the Owner: every table has as many rows as
	// in a database that was only migrated.
	fresh := openShop(t)
	fresh.exec("TRUNCATE products, categories, orders, carts, stock_adjustments, stock_opnames, stock_movements, stock_balances, stock_batches, stock_cost_layers, store_settings, branch_shipping, document_sequences, ledger_queue CASCADE")
	fresh.exec("DELETE FROM warehouses WHERE NOT is_system")
	fresh.exec("DELETE FROM admins")
	var tables []string
	k.must(k.db.Raw("SELECT tablename FROM pg_tables WHERE schemaname = 'public' ORDER BY 1").Scan(&tables).Error)
	own := map[string]int{"admins": 1, "admin_branches": 1, "admin_roles": 1, "sessions": 1, "audit_logs": 1}
	for _, name := range tables {
		var want int
		fresh.get(&want, "SELECT count(*) FROM "+name)
		if n := k.count("SELECT count(*) FROM " + name); n != want+own[name] && name != "ledger_links" && name != "ledger_accounts" {
			t.Errorf("%s has %d rows, want %d", name, n, want+own[name])
		}
	}
	if _, err := os.Stat(k.image); !os.IsNotExist(err) {
		t.Errorf("the image is still there: %v", err)
	}
	if _, _, err := k.c.AuthUsecase.AdminLogin(ctx, "owner@toko.test", ownerPassword, entity.Client{}); err != nil {
		t.Errorf("the owner cannot sign in: %v", err)
	}
	if err := k.db.Exec("DELETE FROM audit_logs").Error; err == nil {
		t.Error("the audit log takes deletes now")
	}
	k.books()

	// And back.
	store, err := pgdump.New(pgdump.Config{DatabaseURL: k.cfg.DatabaseURL(), Dir: k.cfg.Backup.Dir, UploadDir: k.cfg.Upload.Dir, Container: k.cfg.Backup.Container})
	k.must(err)
	file := filepath.Join(k.cfg.Backup.Dir, j.Backup)
	conn, err := k.db.DB()
	k.must(err)
	m := migration.NewMigrator(conn)
	migration.RegisterAll(m)
	if _, _, err := store.Restore(ctx, file, m.Newest()); err == nil {
		t.Fatal("restored under a running server")
	}
	conn.SetMaxIdleConns(0) // the server stops
	if _, _, err := store.Restore(ctx, file, "2026010100"); err == nil {
		t.Fatal("restored a newer version's backup")
	}
	_, before, err := store.Restore(ctx, file, m.Newest())
	k.must(err)
	if before == nil || before.Kind != entity.BackupPreRestore {
		t.Errorf("before = %+v", before)
	}
	if got := k.text(stockState); got != stock {
		t.Errorf("stock after the restore\n%s\nwas\n%s", got, stock)
	}
	if n := k.count("SELECT count(*) FROM orders"); n != orders {
		t.Errorf("%d orders, want %d", n, orders)
	}
	if b, err := os.ReadFile(k.image); err != nil || string(b) != "gambar" {
		t.Errorf("image = %q, %v", b, err)
	}
	k.must(m.Up())
	placed, err := k.order()
	k.must(err)
	k.must(k.pay(placed.Order))
	left, _ := filepath.Glob(filepath.Join(k.cfg.Backup.Dir, ".*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	k.must(filepath.WalkDir(k.cfg.Backup.Dir, func(path string, d fs.DirEntry, err error) error {
		if st, serr := d.Info(); serr == nil && st.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s can be read by others: %v", path, st.Mode())
		}
		return err
	}))
}

func TestPurgeIsRefused(t *testing.T) {
	k := openKeeper(t)
	orders := k.count("SELECT count(*) FROM orders")
	start := func(password, name string, scope entity.PurgeScope) error {
		_, err := k.c.MaintenanceUsecase.StartPurge(ctx, k.by, usecase.PurgeInput{PurgeOptions: entity.PurgeOptions{Scope: scope},
			Password: password, StoreName: name})
		return err
	}
	for name, err := range map[string]error{
		"password": start("salah", "Toko Uji", entity.PurgeAll), "name": start(ownerPassword, "Toko Lain", entity.PurgeAll),
		"scope": start(ownerPassword, "Toko Uji", "some")} {
		if codeOf(err) != apperror.ValidationFailed {
			t.Errorf("wrong %s: %v", name, err)
		}
	}
	k.exec("CREATE TABLE new_table (id int)")
	if err := start(ownerPassword, "Toko Uji", entity.PurgeAll); codeOf(err) != apperror.InternalError {
		t.Errorf("unknown table: %v", err)
	}
	k.exec("DROP TABLE new_table")

	// Without a backup nothing is deleted.
	k.must(os.WriteFile(k.cfg.Backup.Dir, []byte("not a folder"), 0o600))
	if j := k.purge(entity.PurgeOptions{Scope: entity.PurgeAll}); j.Status != entity.DataJobFailed || j.Error != apperror.BackupFailed {
		t.Errorf("job = %+v", j)
	}
	if n := k.count("SELECT count(*) FROM orders"); n != orders {
		t.Errorf("%d of %d orders left", n, orders)
	}
	k.must(os.Remove(k.cfg.Backup.Dir))

	// Daily: one is enough.
	k.c.MaintenanceUsecase.RunDaily(ctx)
	k.c.MaintenanceUsecase.RunDaily(ctx)
	if list, err := k.c.MaintenanceUsecase.Backups(ctx); err != nil || len(list) != 1 || list[0].Kind != entity.BackupDaily {
		t.Errorf("daily = %+v, %v", list, err)
	}
}

func codeOf(err error) string {
	if ae, ok := err.(*apperror.AppError); ok {
		return ae.BizCode
	}
	return ""
}
