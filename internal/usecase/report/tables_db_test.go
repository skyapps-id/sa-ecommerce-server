package report_test

import (
	"errors"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/utils"

	"github.com/shopspring/decimal"
)

var tableCodes = []string{"sales-summary", "sales-transactions", "sales-by-product", "sales-by-category", "sales-by-hour",
	"sales-by-method", "sales-by-courier", "sales-by-region", "sales-flash", "sales-promotions", "sales-cancelled", "top-customers", "payments",
	"cash-book", "cash-flow", "expenses", "tax-vat", "stock-low", "stock-movements", "stock-slow", "stock-expiry",
	"stock-opname", "purchases-by-product"}

func (f *fixture) table(code, group string, page int) *entity.TableReport {
	f.t.Helper()
	r, err := f.uc.Table(ctx, code, nil, nil, group, page)
	if err != nil {
		f.t.Fatalf("%s: %v", code, err)
	}
	return r
}

func same(t *testing.T, name, got string, want int64) {
	t.Helper()
	d, err := decimal.NewFromString(got)
	if err != nil {
		t.Errorf("%s = %q", name, got)
		return
	}
	eq(t, name, d, want)
}

// Every report must at least run on an empty store.
func TestTablesRun(t *testing.T) {
	f := setup(t)
	for _, code := range tableCodes {
		r := f.table(code, "", 1)
		if len(r.Columns) == 0 || r.HasMore {
			t.Errorf("%s = %+v", code, r)
		}
	}
	for name, c := range map[string][3]string{
		"unknown report": {"nope", "", apperror.NotFound},
		"unknown group":  {"sales-summary", "year", apperror.ValidationFailed},
	} {
		_, err := f.uc.Table(ctx, c[0], nil, nil, c[1], 1)
		var ae *apperror.AppError
		if !errors.As(err, &ae) || ae.BizCode != c[2] {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSalesTables(t *testing.T) {
	f := setup(t)
	// Midnight WIB is still the day before in UTC.
	f.order(entity.OrderPaid, "2026-12-01 00:30:00", 9000, 1000, 5000, nil)
	f.order(entity.OrderPaid, "2026-12-02 10:00:00", 100000, 0, 60000, nil)
	f.order(entity.OrderPaid, "2026-12-02 10:59:59", 20000, 0, 10000, nil)
	f.order(entity.OrderPaid, "2026-11-30 23:59:59", 777777, 0, 0, nil)
	f.order(entity.OrderCancelled, "2026-12-02 10:00:00", 50000, 0, 0, "2026-12-03 10:00:00+07")

	r := f.table("sales-summary", "", 1)
	if len(r.Rows) != 2 || r.Rows[0]["period"] != "2026-12-02" || r.Rows[1]["period"] != "2026-12-01" {
		t.Fatalf("days = %+v", r.Rows)
	}
	same(t, "orders", r.Totals["orders"], 3)
	same(t, "total", r.Totals["total"], 130000)
	same(t, "gross profit", r.Totals["gross_profit"], 54000)
	if r := f.table("sales-summary", "month", 1); len(r.Rows) != 1 || r.Rows[0]["period"] != "2026-12-01" {
		t.Errorf("months = %+v", r.Rows)
	}
	if r := f.table("sales-by-hour", "", 1); len(r.Rows) != 2 || r.Rows[1]["hour"] != "10:00–10:59" || r.Rows[1]["orders"] != "2" {
		t.Errorf("hours = %+v", r.Rows)
	}
	if r := f.table("sales-cancelled", "", 1); len(r.Rows) != 1 {
		t.Errorf("cancelled = %+v", r.Rows)
	}
	if r := f.table("sales-transactions", "", 1); r.Rows[2]["paid_at"] != "2026-11-30T17:30:00Z" {
		t.Errorf("transactions = %+v", r.Rows)
	}

	// A guest with a customer's email is that customer.
	customer := utils.NewID()
	f.exec("INSERT INTO customers (id, email, name) VALUES (?, 'a@b.c', 'Ani')", customer)
	f.exec("UPDATE orders SET customer_id = ? WHERE subtotal = 100000", customer)
	if r := f.table("top-customers", "", 1); len(r.Rows) != 1 || r.Rows[0]["orders"] != "3" {
		t.Errorf("customers = %+v", r.Rows)
	}

	if err := f.settings.Put(ctx, entity.SettingTax, entity.TaxSettings{TaxEnabled: true, PurchaseTaxRate: decimal.NewFromInt(11)}); err != nil {
		t.Fatal(err)
	}
	v := f.table("tax-vat", "", 1)
	same(t, "output tax", v.Totals["output_tax"], 12784)
	same(t, "sales base", v.Totals["sales_base"], 129000-12784)
	same(t, "after tax", f.table("sales-by-product", "", 1).Totals["gross_profit"], 129000-12784-75000)
}

// Sorting is by amount, not by its digits, and totals cover every page.
func TestTablePages(t *testing.T) {
	f := setup(t)
	for i := range entity.ReportPageSize + 1 {
		f.order(entity.OrderPaid, "2026-12-02 10:00:00", int64(1000*(i+1)), 0, 0, nil)
	}
	f.cash("2026-12-08", "expense", "ads", "posted", 9000)
	f.cash("2026-12-08", "expense", "courier", "posted", 10000)
	if r := f.table("expenses", "", 1); len(r.Rows) != 2 || r.Rows[0]["amount"] != "10000.00" {
		t.Errorf("expenses = %+v", r.Rows)
	}
	one, two := f.table("sales-transactions", "", 1), f.table("sales-transactions", "", 2)
	if len(one.Rows) != entity.ReportPageSize || !one.HasMore || len(two.Rows) != 1 || two.HasMore {
		t.Fatalf("pages: %d %v, %d %v", len(one.Rows), one.HasMore, len(two.Rows), two.HasMore)
	}
	for _, r := range []*entity.TableReport{one, two} {
		same(t, "goods", r.Totals["goods"], 1326000)
	}
}

func TestStockTables(t *testing.T) {
	f := setup(t)
	f.exec("INSERT INTO stock_balances (id, variant_id, warehouse_id, qty_on_hand, avg_cost) VALUES (?, ?, ?, 7, 1000)",
		utils.NewID(), f.variant, f.store)
	f.adjust("2026-11-20", "opening", 5, 5000)
	f.adjust("2026-12-03", "found", 4, 4000)
	f.adjust("2026-12-04", "damage", -1, -1000)
	f.adjust("2026-12-29", "damage", -1, -1000)
	move := func(from, to string) map[string]string {
		r, err := f.uc.Table(ctx, "stock-movements", date(from), date(to), "", 1)
		if err != nil || len(r.Rows) != 1 {
			t.Fatalf("movements = %v %+v", err, r)
		}
		return r.Rows[0]
	}
	row := move("2026-12-01", "2026-12-10")
	for k, want := range map[string]int64{"opening": 5, "qty_in": 4, "qty_out": 1, "closing": 8} {
		same(t, k, row[k], want)
	}
	if r := f.table("stock-slow", "", 1); len(r.Rows) != 1 || r.Rows[0]["value"] != "7000" {
		t.Errorf("slow = %+v", r.Rows)
	}
	f.order(entity.OrderPaid, "2026-12-02 10:00:00", 1000, 0, 0, nil)
	if r := f.table("stock-slow", "", 1); len(r.Rows) != 0 {
		t.Errorf("sold in the period, still slow: %+v", r.Rows)
	}
}

func TestGatewaySource(t *testing.T) {
	f := setup(t)
	channel := utils.NewID()
	f.exec("INSERT INTO payment_channels (id, provider, method, label) VALUES (?, 'doku', 'Q', 'QRIS')", channel)
	o := f.order(entity.OrderPaid, "2026-12-01 10:00:00", 30000, 0, 0, nil)
	f.exec(`INSERT INTO payments (id, order_id, provider, invoice_no, method, amount, status, expires_at, paid_at, paid_date, channel_id, requires_clearing)
		VALUES (?, ?, 'doku', 'x', 'Q', 30000, 'paid', now(), '2026-12-01 10:00+07', '2026-12-01', ?, true)`, utils.NewID(), o, channel)
	// Listed before any payout, with where it comes from.
	r, err := f.uc.GatewayFees(ctx, nil, nil)
	if err != nil || len(r.Channels) != 1 || r.Channels[0].Provider != "doku" || r.Channels[0].Received != 1 {
		t.Fatalf("gateway = %v %+v", err, r)
	}
	eq(t, "waiting", r.Waiting, 30000)
	eq(t, "received", r.Received, 30000)
	eq(t, "gross", r.Gross, 0)
	if p := f.table("payments", "", 1).Rows; len(p) != 1 || p[0]["provider"] != "doku" || p[0]["method"] != "QRIS" || p[0]["payout"] != "waiting" {
		t.Errorf("payments = %+v", p)
	}
}
