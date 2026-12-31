package report_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	reporeport "sa-ecommerce/server/internal/repository/report"
	reposettings "sa-ecommerce/server/internal/repository/settings"
	"sa-ecommerce/server/internal/testsql"
	"sa-ecommerce/server/internal/usecase/report"
	"sa-ecommerce/server/internal/utils"
)

// The figures are SQL, so they run on a real, throwaway database (see
// usecase/finance): TEST_DATABASE_URL=postgres://...

var ctx = context.Background()

type fixture struct {
	t        *testing.T
	db       *gorm.DB
	uc       *report.Usecase
	settings *reposettings.Repository
	variant  string
	free     string // a variant without a cost
	unit     string
	store    string
	account  string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	root, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "report_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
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
	clock.Set(func() time.Time { return time.Date(2026, 12, 29, 5, 0, 0, 0, time.UTC) })
	t.Cleanup(func() { clock.Set(nil) })

	settings := reposettings.NewRepository(db)
	f := &fixture{t: t, db: db, settings: settings, uc: report.NewUsecase(reporeport.NewRepository(db), settings),
		variant: utils.NewID(), free: utils.NewID(), account: utils.NewID()}
	f.get(&f.unit, "SELECT id FROM units_of_measure WHERE code = 'PCS'")
	f.get(&f.store, "SELECT id FROM warehouses WHERE is_online")
	parent, category, product := utils.NewID(), utils.NewID(), utils.NewID()
	f.exec("INSERT INTO categories (id, name, slug) VALUES (?, 'Rumah', 'rumah')", parent)
	f.exec("INSERT INTO categories (id, name, slug, parent_id) VALUES (?, 'Dapur', 'dapur', ?)", category, parent)
	f.exec("INSERT INTO products (id, name, slug, category_id) VALUES (?, 'Panci', 'panci', ?)", product, category)
	for sku, id := range map[string]string{"A": f.variant, "B": f.free} {
		f.exec(`INSERT INTO product_variants (id, product_id, sku, options, price, weight_gram, uom_id)
			VALUES (?, ?, ?, jsonb_build_object('v', ?::text), 50000, 1, ?)`,
			id, product, sku, sku, f.unit)
	}
	f.exec("INSERT INTO cash_accounts (id, code, name, type) VALUES (?, 'BCA', 'BCA', 'bank')", f.account)
	return f
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if err := f.db.Exec(q, args...).Error; err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) get(dst any, q string, args ...any) {
	f.t.Helper()
	if err := f.db.Raw(q, args...).Row().Scan(dst); err != nil {
		f.t.Fatal(err)
	}
}

// order is paid at a WIB wall time; cost < 0 leaves the item without a cost.
func (f *fixture) order(status entity.OrderStatus, paid string, goods, shipping, cost int64, cancelled any) string {
	f.t.Helper()
	id := utils.NewID()
	f.exec(testsql.Checkout+`INSERT INTO orders (id, order_no, status, contact_name, email, phone, courier_code, courier_name, courier_service,
		service_name, subtotal, shipping_cost, total, total_weight_gram, checkout_id, branch_id, expires_at, paid_at, cancelled_at)
		VALUES (?, ?, ?, 'a', 'a@b.c', '1', 'x', 'x', 'x', 'x', ?, ?, ?, 1, `+testsql.OrderKeys+`, now(), ?, ?)`,
		id, "SA-"+id[24:], status, goods, shipping, goods+shipping, paid+"+07", cancelled)
	var cogs any
	if cost >= 0 {
		cogs = cost
	}
	f.exec(`INSERT INTO order_items (id, order_id, product_id, variant_id, product_name, product_slug, sku, price, quantity,
		weight_gram, line_total, cogs_amount)
		SELECT ?, ?, product_id, id, 'Panci', 'panci', sku, ?, 1, 1, ?, ? FROM product_variants WHERE id = ?`,
		utils.NewID(), id, goods, goods, cogs, f.variant)
	return id
}

func (f *fixture) move(date, kind, ref, refID string, line any, qty, cost int64) {
	f.t.Helper()
	f.exec(`INSERT INTO stock_movements (id, occurred_at, business_date, movement_type, reference_type, reference_id,
		reference_line_id, variant_id, warehouse_id, qty, uom_id, factor, qty_base, total_cost, balance_after)
		VALUES (?, now(), ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, 0)`,
		utils.NewID(), date, kind, ref, refID, line, f.variant, f.store, qty, f.unit, qty, cost)
}

func (f *fixture) adjust(date, reason string, qty, cost int64) {
	f.t.Helper()
	doc, line := utils.NewID(), utils.NewID()
	f.exec("INSERT INTO stock_adjustments (id, warehouse_id, business_date, status) VALUES (?, ?, ?, 'posted')", doc, f.store, date)
	f.exec(`INSERT INTO stock_adjustment_lines (id, stock_adjustment_id, line_number, variant_id, uom_id, factor, reason, qty)
		VALUES (?, ?, 1, ?, ?, 1, ?, ?)`, line, doc, f.variant, f.unit, reason, qty)
	f.move(date, "adjustment", "stock_adjustment", doc, line, qty, cost)
}

func (f *fixture) cash(date, kind, category, status string, amount int64) {
	f.t.Helper()
	id := utils.NewID()
	var cat, counted any
	if category != "" {
		var s string
		f.get(&s, "SELECT id FROM expense_categories WHERE system_key = ?", category)
		cat = s
	}
	if kind == "adjustment" {
		counted = 0
	}
	f.exec(`INSERT INTO cash_transactions (id, client_id, number, type, business_date, cash_account_id, expense_category_id,
		amount, counted_balance, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, id, id, kind, date, f.account, cat, amount, counted, status)
}

func (f *fixture) supplier(name string) string {
	id := utils.NewID()
	f.exec("INSERT INTO suppliers (id, code, name) VALUES (?, ?, ?)", id, name, name)
	return id
}

func (f *fixture) purchase(date, status string, supplier, due any, total, paid, tax int64) {
	f.t.Helper()
	kind := "cash"
	if due != nil {
		kind = "credit"
	}
	f.exec(`INSERT INTO purchases (id, supplier_id, warehouse_id, business_date, status, payment_type, due_date,
		subtotal_amount, tax_amount, total_amount, paid_amount) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		utils.NewID(), supplier, f.store, date, status, kind, due, total-tax, tax, total, paid)
}

func (f *fixture) returned(date, supplier, settlement string, total, cogs int64) {
	f.t.Helper()
	var refund any
	if settlement == "cash_refund" {
		refund = f.account
	}
	f.exec(`INSERT INTO purchase_returns (id, supplier_id, warehouse_id, business_date, settlement, refund_cash_account_id,
		total_amount, cogs_amount, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'posted')`,
		utils.NewID(), supplier, f.store, date, settlement, refund, total, cogs)
}

func date(s string) *time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return &t
}

func eq(t *testing.T, name string, got decimal.Decimal, want int64) {
	t.Helper()
	if !got.Equal(decimal.NewFromInt(want)) {
		t.Errorf("%s = %s, want %d", name, got, want)
	}
}

func TestProfit(t *testing.T) {
	f := setup(t)
	// The first and last second of December in WIB count; the ones around it do not.
	f.order(entity.OrderPaid, "2026-12-01 00:00:00", 100000, 10000, 60000, nil)
	f.order(entity.OrderCompleted, "2026-12-29 23:59:59", 50000, 5000, 20000, nil)
	f.order(entity.OrderPaid, "2026-12-30 00:00:00", 999999, 0, 1, nil)
	f.order(entity.OrderPaid, "2026-11-30 23:59:59", 40000, 0, 30000, nil)
	f.order(entity.OrderShipped, "2026-12-10 10:00:00", 30000, 0, -1, nil)
	// Cancelled after payment: no sale. One came back in stock, one did not.
	back := f.order(entity.OrderCancelled, "2026-12-05 10:00:00", 70000, 0, 7000, "2026-12-06 10:00:00+07")
	f.move("2026-12-05", "issue", "order", back, nil, -1, -7000)
	f.move("2026-12-06", "reversal", "order", back, nil, 1, 7000)
	lost := f.order(entity.OrderCancelled, "2026-12-05 10:00:00", 70000, 0, 8000, "2026-12-07 10:00:00+07")
	f.move("2026-12-05", "issue", "order", lost, nil, -1, -8000)

	f.adjust("2026-12-02", "opening", 10, 500000)
	f.adjust("2026-12-03", "damage", -1, -3000)
	f.adjust("2026-12-03", "found", 1, 1000)
	f.move("2026-12-04", "adjustment", "stock_opname", utils.NewID(), nil, -1, -2000)

	f.cash("2026-12-08", "expense", "ads", "posted", 15000)
	f.cash("2026-12-08", "expense", "courier", "posted", 12000)
	f.cash("2026-12-08", "expense", "gateway_fee", "posted", 500)
	f.cash("2026-12-08", "expense", "ads", "voided", 99000)
	f.cash("2026-11-30", "expense", "ads", "posted", 4000)
	f.cash("2026-12-08", "other_income", "", "posted", 6000)
	f.cash("2026-12-08", "capital_in", "", "posted", 1000000)
	f.cash("2026-12-08", "adjustment", "", "posted", -700)
	for status, fee := range map[string]int64{"posted": 1500, "cancelled": 9999} {
		id := utils.NewID()
		f.exec(`INSERT INTO clearing_settlements (id, client_id, number, provider, received_date, cash_account_id, gross_amount,
			fee_amount, net_amount, item_count, status) VALUES (?, ?, ?, 'doku', '2026-12-09', ?, 100000, ?, ?, 1, ?)`,
			id, id, id, f.account, fee, 100000-fee, status)
	}
	s := f.supplier("S1")
	f.returned("2026-12-10", s, "reduce_debt", 9000, 7500)
	f.returned("2026-12-10", s, "replacement", 9000, 7500)

	r, err := f.uc.Profit(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Period.From != *date("2026-12-01") || r.Period.To != *date("2026-12-29") ||
		r.PreviousPeriod.From != *date("2026-11-02") || r.PreviousPeriod.To != *date("2026-11-30") {
		t.Fatalf("periods = %+v %+v", r.Period, r.PreviousPeriod)
	}
	n := r.Now
	if n.Orders != 3 || n.UncostedOrders != 1 {
		t.Errorf("orders = %d, uncosted %d", n.Orders, n.UncostedOrders)
	}
	eq(t, "goods", n.Goods, 180000)
	eq(t, "cogs", n.COGS, 80000)
	eq(t, "return difference", n.ReturnDifference, 1500)
	eq(t, "gross profit", n.GrossProfit(), 101500)
	eq(t, "shipping", n.Shipping, 15000)
	eq(t, "other income", n.OtherIncome, 6000)
	eq(t, "stock difference", n.StockDifference, -3000-2000-8000)
	eq(t, "cash difference", n.CashDifference, -700)
	eq(t, "expenses", n.TotalExpenses(), 15000+12000+2000)
	eq(t, "net profit", n.NetProfit(), 101500+15000+6000-13000-700-29000)
	if len(n.Expenses) != 3 || n.Expenses[0].SystemKey != "ads" || n.Expenses[2].SystemKey != entity.ExpenseGatewayFee {
		t.Errorf("expenses = %+v", n.Expenses)
	}
	eq(t, "gateway fee", n.Expenses[2].Amount, 2000)
	eq(t, "previous net", r.Previous.NetProfit(), 40000-30000-4000)

	if err := f.settings.Put(ctx, entity.SettingTax, entity.TaxSettings{TaxEnabled: true, PurchaseTaxRate: decimal.NewFromInt(11)}); err != nil {
		t.Fatal(err)
	}
	r, err = f.uc.Profit(ctx, nil, nil)
	if err != nil || !r.TaxEnabled {
		t.Fatal(err, r)
	}
	eq(t, "output tax", r.Now.OutputTax, 17838)
	eq(t, "net sales", r.Now.NetSales(), 180000-17838)
}

func TestPeriod(t *testing.T) {
	f := setup(t)
	if _, err := f.uc.Profit(ctx, date("2026-01-01"), date("2026-12-31")); err != nil {
		t.Errorf("a year: %v", err)
	}
	for name, p := range map[string][2]*time.Time{
		"backwards": {date("2026-12-02"), date("2026-12-01")},
		"too long":  {date("2025-01-01"), date("2026-12-29")},
	} {
		_, err := f.uc.Purchases(ctx, p[0], p[1])
		var ae *apperror.AppError
		if !errors.As(err, &ae) || ae.BizCode != apperror.ValidationFailed {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Only an end: from the first of its month.
	r, err := f.uc.GatewayFees(ctx, nil, date("2026-11-20"))
	if err != nil || r.Period.From != *date("2026-11-01") || len(r.Channels) != 0 {
		t.Errorf("open start = %v %+v", err, r)
	}
}

func TestStockValue(t *testing.T) {
	f := setup(t)
	second := utils.NewID()
	f.exec("INSERT INTO warehouses (id, branch_id, code, name) VALUES (?, (SELECT id FROM branches WHERE is_hq), 'G2', 'Gudang 2')", second)
	for _, c := range []struct {
		variant, warehouse string
		qty, cost          int64
	}{{f.variant, f.store, 10, 2500}, {f.variant, second, 4, 2500}, {f.free, f.store, 3, 0}} {
		f.exec("INSERT INTO stock_balances (id, variant_id, warehouse_id, qty_on_hand, avg_cost) VALUES (?, ?, ?, ?, ?)",
			utils.NewID(), c.variant, c.warehouse, c.qty, c.cost)
	}
	r, err := f.uc.StockValue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "total", r.Total, 35000)
	if r.Variants != 2 || r.Uncosted != 1 || len(r.Warehouses) != 2 || len(r.Categories) != 1 {
		t.Fatalf("report = %+v", r)
	}
	eq(t, "main warehouse", r.Warehouses[0].Value, 25000)
	if w := r.Warehouses[0]; w.Variants != 2 || w.ID != f.store {
		t.Errorf("warehouse = %+v", w)
	}
	if c := r.Categories[0]; c.Name != "Dapur" || c.Parent != "Rumah" {
		t.Errorf("category = %+v", c)
	}
}

func TestPurchasesAndAging(t *testing.T) {
	f := setup(t)
	a, b := f.supplier("A"), f.supplier("B")
	f.purchase("2026-12-01", "posted", a, "2026-12-29", 111000, 11000, 11000) // due today: not late
	f.purchase("2026-12-02", "posted", a, "2026-12-28", 50000, 0, 0)          // 1 day
	f.purchase("2026-12-03", "posted", nil, nil, 20000, 20000, 0)
	f.purchase("2026-12-03", "voided", a, "2026-12-28", 77000, 0, 0)
	f.purchase("2026-12-03", "draft", a, "2026-12-28", 77000, 0, 0)
	f.purchase("2026-10-01", "posted", b, "2026-10-29", 5000, 0, 0) // 61 days
	f.purchase("2026-08-01", "posted", b, "2026-09-29", 7000, 0, 0) // 91 days
	f.returned("2026-12-05", b, "cash_refund", 3000, 3000)

	r, err := f.uc.Purchases(ctx, date("2026-12-01"), date("2026-12-29"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Invoices != 3 || len(r.Suppliers) != 3 || r.MoreSuppliers {
		t.Fatalf("report = %+v", r)
	}
	eq(t, "total", r.Total, 181000)
	eq(t, "tax", r.Tax, 11000)
	eq(t, "cash", r.Cash, 20000)
	eq(t, "credit", r.Credit, 161000)
	eq(t, "returns", r.Returns, 3000)
	if s := r.Suppliers; s[0].Supplier != "A" || s[0].Invoices != 2 || s[1].SupplierID != "" || s[2].Supplier != "B" || s[2].Invoices != 0 {
		t.Errorf("suppliers = %+v", s)
	}

	d, err := f.uc.PayableAging(ctx)
	if err != nil || len(d.Suppliers) != 2 || d.Suppliers[0].Supplier != "A" {
		t.Fatalf("aging = %v %+v", err, d)
	}
	eq(t, "not due", d.Total.NotDue, 100000)
	eq(t, "1-30", d.Total.To30, 50000)
	eq(t, "31-60", d.Total.To60, 0)
	eq(t, "61-90", d.Total.To90, 5000)
	eq(t, "over 90", d.Total.Over90, 7000)
	eq(t, "debt", d.Total.Total(), 162000)
}

func TestGatewayFees(t *testing.T) {
	f := setup(t)
	pay := func(channel string, amount int64) (string, string) {
		o := f.order(entity.OrderPaid, "2026-12-01 10:00:00", amount, 0, 0, nil)
		id := utils.NewID()
		f.exec(testsql.Payment("id, provider, invoice_no, amount, status, expires_at", "?, 'doku', ?, ?, 'paid', now()"), o, id, id, amount, o)
		return id, channel
	}
	qris, va := utils.NewID(), utils.NewID()
	f.exec("INSERT INTO payment_channels (id, provider, method, label) VALUES (?, 'doku', 'Q', 'QRIS'), (?, 'doku', 'V', 'VA')", qris, va)
	s := utils.NewID()
	f.exec(`INSERT INTO clearing_settlements (id, client_id, number, provider, received_date, cash_account_id, gross_amount,
		fee_amount, net_amount, item_count) VALUES (?, 'x', 'PC-1', 'doku', '2026-12-09', ?, 300000, 1000, 299000, 3)`, s, f.account)
	for _, p := range []struct {
		channel string
		amount  int64
	}{{qris, 100000}, {qris, 100000}, {va, 100000}} {
		id, c := pay(p.channel, p.amount)
		f.exec(`INSERT INTO clearing_settlement_lines (id, settlement_id, payment_id, channel_id, order_no, item_date, amount)
			VALUES (?, ?, ?, ?, 'x', '2026-12-01', ?)`, utils.NewID(), s, id, c, p.amount)
	}
	r, err := f.uc.GatewayFees(ctx, nil, nil)
	if err != nil || len(r.Channels) != 2 {
		t.Fatalf("fees = %v %+v", err, r)
	}
	eq(t, "gross", r.Gross, 300000)
	eq(t, "fee", r.Fee, 1000)
	eq(t, "qris", r.Channels[0].Fee, 667)
	eq(t, "va", r.Channels[1].Fee, 333)
	if r.Channels[0].Payments != 2 {
		t.Errorf("payments = %+v", r.Channels[0])
	}
}
