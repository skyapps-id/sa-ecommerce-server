package report_test

import (
	"errors"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/testsql"
	"sa-ecommerce/server/internal/utils"

	"github.com/shopspring/decimal"
)

var tableCodes = []string{"sales-summary", "sales-transactions", "sales-by-product", "sales-by-category", "sales-by-hour",
	"sales-by-method", "sales-by-courier", "sales-by-region", "sales-flash", "sales-promotions", "sales-cancelled", "top-customers", "payments",
	"cash-book", "cash-flow", "expenses", "tax-vat", "receivable-aging", "stock-low", "stock-movements", "stock-slow", "stock-expiry",
	"stock-opname", "purchases-by-product", "sales-unpaid", "delivery-speed", "flash-sessions", "customers-retention",
	"loyalty-tiers", "loyalty-points", "reviews-by-product", "stock-as-of",
	"sales-by-branch", "sales-by-seller", "sales-by-buyer", "sales-discounts", "sales-returns", "deliveries-by-driver", "refunds", "receivable-payments",
	"stock-adjustments", "stock-transfers", "purchases-transactions", "purchases-returns", "purchases-payments"}

func (f *fixture) table(code, group string, page int) *entity.TableReport {
	f.t.Helper()
	r, err := f.uc.Table(ctx, code, nil, nil, group, "", page, false)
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
		_, err := f.uc.Table(ctx, c[0], nil, nil, c[1], "", 1, false)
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
	all, err := f.uc.Table(ctx, "sales-transactions", nil, nil, "", "", 2, true)
	if err != nil || len(all.Rows) != entity.ReportPageSize+1 || all.HasMore || all.Page != 1 {
		t.Fatalf("all rows: %v, %d %v", err, len(all.Rows), all.HasMore)
	}
	for _, r := range []*entity.TableReport{one, two, all} {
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
		r, err := f.uc.Table(ctx, "stock-movements", date(from), date(to), "", "", 1, false)
		if err != nil || len(r.Rows) != 1 {
			t.Fatalf("movements = %v %+v", err, r)
		}
		return r.Rows[0]
	}
	row := move("2026-12-01", "2026-12-10")
	for k, want := range map[string]int64{"opening": 5, "qty_in": 4, "qty_out": 1, "closing": 8} {
		same(t, k, row[k], want)
	}
	asOf := func(day string) map[string]string {
		r, err := f.uc.Table(ctx, "stock-as-of", nil, date(day), "", "", 1, false)
		if err != nil || len(r.Rows) != 1 || !r.AsOf {
			t.Fatalf("stock as of %s = %v %+v", day, err, r)
		}
		return r.Rows[0]
	}
	for day, want := range map[string]int64{"2026-11-30": 5, "2026-12-03": 9, "2026-12-04": 8, "2026-12-29": 7} {
		same(t, "stock on "+day, asOf(day)["on_hand"], want)
		same(t, "value on "+day, asOf(day)["value"], want*1000)
	}
	if r, err := f.uc.Table(ctx, "stock-as-of", nil, date("2026-11-01"), "", "", 1, false); err != nil || len(r.Rows) != 0 {
		t.Errorf("before any stock = %v %+v", err, r)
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
	f.exec(testsql.Payment("id, provider, invoice_no, method, amount, status, expires_at, paid_at, paid_date, channel_id, requires_clearing",
		"?, 'doku', 'x', 'Q', 30000, 'paid', now(), '2026-12-01 10:00+07', '2026-12-01', ?, true"), o, utils.NewID(), channel, o)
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

func TestUnpaidAndDelivery(t *testing.T) {
	f := setup(t)
	unpaid := f.order(entity.OrderExpired, "2026-12-02 10:00:00", 7000, 0, 0, nil)
	f.exec("UPDATE orders SET paid_at = NULL, created_at = '2026-12-02 10:00+07' WHERE id = ?", unpaid)
	waiting := f.order(entity.OrderPendingPayment, "2026-12-02 10:00:00", 8000, 0, 0, nil)
	f.exec("UPDATE orders SET paid_at = NULL, created_at = '2026-12-02 10:00+07' WHERE id = ?", waiting)
	f.order(entity.OrderCancelled, "2026-12-02 10:00:00", 9000, 0, 0, "2026-12-03 10:00:00+07") // paid first
	r := f.table("sales-unpaid", "", 1)
	if len(r.Rows) != 1 || r.Rows[0]["status"] != "EXPIRED" {
		t.Fatalf("unpaid = %+v", r.Rows)
	}
	same(t, "unpaid", r.Totals["total"], 7000)

	fast := f.order(entity.OrderDelivered, "2026-12-05 08:00:00", 1000, 0, 0, nil)
	f.exec(`UPDATE orders SET processing_at = paid_at + interval '1 hour', shipped_at = paid_at + interval '3 hours',
		delivered_at = paid_at + interval '27 hours' WHERE id = ?`, fast)
	slow := f.order(entity.OrderShipped, "2026-12-05 08:00:00", 1000, 0, 0, nil)
	f.exec("UPDATE orders SET processing_at = paid_at + interval '3 hours', shipped_at = paid_at + interval '9 hours' WHERE id = ?", slow)
	pickup := f.order(entity.OrderCompleted, "2026-12-05 08:00:00", 1000, 0, 0, nil)
	f.exec("UPDATE orders SET courier_code = 'pickup' WHERE id = ?", pickup)
	f.exec("INSERT INTO shipments (id, order_id, courier_code, courier_name, tracking_no) VALUES (?, ?, 'x', 'x', 'NEW')", utils.NewID(), slow)
	for i, no := range []string{"NEW", "NEW", "OLD"} {
		f.exec(`INSERT INTO shipment_events (id, order_id, tracking_no, status, source, happened_at)
			VALUES (?, ?, ?, 'delivery_failed', 'courier', now() + make_interval(hours => ?))`, utils.NewID(), []string{slow, slow, fast}[i], no, i)
	}
	s := f.table("delivery-speed", "", 1)
	if len(s.Rows) != 1 {
		t.Fatalf("speed = %+v", s.Rows)
	}
	for k, want := range map[string]int64{"orders": 2, "arrived": 1, "to_pack": 120, "to_ship": 240, "in_transit": 1440, "to_door": 1620, "failed": 1} {
		same(t, k, s.Rows[0][k], want)
	}
}

func TestFlashSessions(t *testing.T) {
	f := setup(t)
	sale, item, idle := utils.NewID(), utils.NewID(), utils.NewID()
	for id, title := range map[string]string{sale: "Siang", idle: "Sepi"} {
		f.exec("INSERT INTO flash_sales (id, title, starts_at, ends_at) VALUES (?, ?, '2026-12-05 12:00+07', '2026-12-05 14:00+07')", id, title)
	}
	f.exec("INSERT INTO flash_sale_items (id, flash_sale_id, variant_id, flash_price, quota) VALUES (?, ?, ?, 1000, 8)", item, sale, f.variant)
	f.exec("INSERT INTO flash_sale_items (id, flash_sale_id, variant_id, flash_price, quota) VALUES (?, ?, ?, 1000, 5)", utils.NewID(), sale, f.free)
	sold := f.order(entity.OrderPaid, "2026-12-05 12:30:00", 1000, 0, 400, nil)
	gone := f.order(entity.OrderCancelled, "2026-12-05 12:30:00", 1000, 0, 400, "2026-12-06 10:00:00+07")
	f.exec("UPDATE order_items SET flash_sale_item_id = ? WHERE order_id IN (?, ?)", item, sold, gone)
	r := f.table("flash-sessions", "", 1)
	if len(r.Rows) != 2 || r.Rows[0]["flash_sale"] != "Sepi" || r.Rows[0]["sold_share"] != "" || r.Rows[0]["items"] != "0" {
		t.Fatalf("sessions = %+v", r.Rows)
	}
	// Two products do not double the quota or the sales.
	for k, want := range map[string]int64{"products": 2, "quota": 13, "items": 1, "orders": 1, "sales": 1000, "gross_profit": 600} {
		same(t, k, r.Rows[1][k], want)
	}
	if r.Rows[1]["sold_share"] != "7.7" {
		t.Errorf("share = %q", r.Rows[1]["sold_share"])
	}
}

func TestCustomerTables(t *testing.T) {
	f := setup(t)
	ani, budi := utils.NewID(), utils.NewID()
	f.exec("INSERT INTO customers (id, email, name) VALUES (?, 'ani@b.c', 'Ani'), (?, 'budi@b.c', 'Budi')", ani, budi)
	order := func(paid string, total int64, customer any, email string) string {
		id := f.order(entity.OrderCompleted, paid, total, 0, 0, nil)
		f.exec("UPDATE orders SET customer_id = ?, email = ? WHERE id = ?", customer, email, id)
		return id
	}
	order("2026-10-01 10:00:00", 1, nil, "Ani@b.c") // as a guest, before her account
	order("2026-12-01 10:00:00", 1000, ani, "ani@b.c")
	first := order("2026-12-02 10:00:00", 2000, budi, "budi@b.c")
	order("2026-12-09 10:00:00", 4000, budi, "budi@b.c")
	order("2026-12-02 11:00:00", 8000, nil, "tamu@b.c")
	f.order(entity.OrderCancelled, "2026-11-01 10:00:00", 1, 0, 0, nil)

	r := f.table("customers-retention", "month", 1)
	if len(r.Rows) != 1 {
		t.Fatalf("months = %+v", r.Rows)
	}
	for k, want := range map[string]int64{"buyers": 3, "new_buyers": 2, "returning_buyers": 1, "orders": 4, "new_sales": 14000,
		"returning_sales": 1000, "total": 15000} {
		same(t, k, r.Rows[0][k], want)
	}
	// By day, the second day of a new buyer is a return.
	if r := f.table("customers-retention", "day", 1); len(r.Rows) != 3 || r.Rows[0]["returning_buyers"] != "1" || r.Totals["new_buyers"] != "2" {
		t.Errorf("days = %+v %v", r.Rows, r.Totals)
	}

	f.exec("INSERT INTO customer_points (customer_id, year, points) VALUES (?, 2026, 500), (?, 2026, 99), (?, 2025, 5000)", ani, budi, budi)
	tiers := f.table("loyalty-tiers", "", 1)
	if len(tiers.Rows) != 4 || !tiers.Snapshot {
		t.Fatalf("tiers = %+v", tiers)
	}
	for i, want := range []int64{0, 1, 0, 1} { // platinum, gold, silver, bronze
		same(t, tiers.Rows[i]["tier"], tiers.Rows[i]["customers"], want)
	}
	same(t, "points", tiers.Totals["points"], 599)
	f.exec("INSERT INTO point_entries (id, customer_id, order_id, year, points, created_at) VALUES (?, ?, ?, 2026, 99, '2026-12-01 00:10+07')",
		utils.NewID(), budi, first)
	if p := f.table("loyalty-points", "day", 1); len(p.Rows) != 1 || p.Rows[0]["period"] != "2026-12-01" || p.Rows[0]["points"] != "99" {
		t.Errorf("points = %+v", p.Rows)
	}

	f.exec(`INSERT INTO product_reviews (id, order_item_id, product_id, rating, reply, is_hidden, created_at)
		SELECT gen_random_uuid(), i.id, i.product_id, CASE WHEN o.id = ?::uuid THEN 1 ELSE 4 END, CASE WHEN o.id = ?::uuid THEN 'Maaf' ELSE '' END,
		       o.id = ?::uuid, '2026-12-10' FROM order_items i JOIN orders o ON o.id = i.order_id WHERE o.total IN (2000, 4000)`, first, first, first)
	v := f.table("reviews-by-product", "", 1)
	if len(v.Rows) != 1 || v.Rows[0]["rating"] != "2.5" {
		t.Fatalf("reviews = %+v", v.Rows)
	}
	for k, want := range map[string]int64{"reviews": 2, "low": 1, "unanswered": 1, "hidden": 1} {
		same(t, k, v.Rows[0][k], want)
	}
}

// storeSale is qty half-dozens of the variant sold at a WIB wall time; some of
// its pieces may come back the same way.
func (f *fixture) storeSale(status, sold string, qty, total, cost int64) (sale, line string) {
	f.t.Helper()
	sale, line = utils.NewID(), utils.NewID()
	f.exec(`INSERT INTO store_sales (id, number, warehouse_id, business_date, sold_at, status, buyer_name, goods_amount, discount_amount,
		total_amount, cogs_amount, payment_method, cash_account_id, voided_at, void_reason)
		VALUES (?, ?, ?, ?::date, ?, ?, 'Toni', ?, 1000, ?, ?, 'qris', ?, CASE WHEN ? = 'voided' THEN now() END, 'salah')`,
		sale, "SO-"+sale[24:], f.store, sold[:10], sold+"+07", status, total+1000, total, cost, f.account, status)
	f.exec(`INSERT INTO store_sale_lines (id, store_sale_id, line_number, variant_id, uom_id, factor, qty, unit_price, net_amount, line_amount, cogs_amount)
		VALUES (?, ?, 1, ?, ?, 6, ?, 0, ?, ?, ?)`, line, sale, f.variant, f.unit, qty, total, total, cost)
	return sale, line
}

func (f *fixture) storeReturn(sale, line, at, qty string, amount, cost, lost int64) {
	f.t.Helper()
	id := utils.NewID()
	f.exec(`INSERT INTO store_sale_returns (id, client_id, number, store_sale_id, warehouse_id, business_date, cash_account_id, total_amount,
		cogs_amount, written_off_amount, reason, created_at) VALUES (?, ?, ?, ?, ?, ?::date, ?, ?, ?, ?, 'rusak', ?)`,
		id, id, "RSO-"+id[24:], sale, f.store, at[:10], f.account, amount, cost, lost, at+"+07")
	f.exec(`INSERT INTO store_sale_return_lines (id, store_sale_return_id, store_sale_line_id, line_number, qty, restock, line_amount, cogs_amount)
		VALUES (?, ?, ?, 1, CAST(? AS numeric), false, ?, ?)`, utils.NewID(), id, line, qty, amount, cost)
}

// Online and store sales add up, and each can be seen alone.
func TestSalesChannels(t *testing.T) {
	f := setup(t)
	f.order(entity.OrderPaid, "2026-12-28 10:00:00", 100000, 5000, 60000, nil)
	sale, line := f.storeSale("posted", "2026-12-28 11:00:00", 2, 24000, 12000)
	f.storeReturn(sale, line, "2026-12-29 09:00:00", "0.25", 3000, 1500, 1500)
	f.storeSale("voided", "2026-12-28 12:00:00", 1, 77000, 1)
	f.storeSale("draft", "2026-12-28 12:00:00", 1, 88000, 1)

	// Two half-dozens are 12 pieces, and a quarter of one is 1.5.
	for channel, want := range map[entity.SalesChannel]struct{ orders, total, goods, cogs int64 }{
		"": {2, 126000, 122000, 70500}, entity.ChannelOnline: {1, 105000, 100000, 60000}, entity.ChannelStore: {1, 21000, 22000, 10500},
	} {
		get := func(code string) *entity.TableReport {
			r, err := f.uc.Table(ctx, code, nil, nil, "month", channel, 1, false)
			if err != nil || !r.Channeled {
				t.Fatalf("%s: %v", code, err)
			}
			return r
		}
		name := string(channel) + " "
		r := get("sales-summary")
		same(t, name+"orders", r.Totals["orders"], want.orders)
		same(t, name+"total", r.Totals["total"], want.total)
		same(t, name+"goods", r.Totals["goods"], want.goods)
		same(t, name+"cogs", r.Totals["cogs"], want.cogs)
		same(t, name+"hours", get("sales-by-hour").Totals["total"], want.total)
		same(t, name+"transactions", get("sales-transactions").Totals["total"], want.total)
		// The order's shipping is no item; its discounts are off the items.
		items := want.total
		if channel != entity.ChannelStore {
			items -= 5000
		}
		same(t, name+"products", get("sales-by-product").Totals["sales"], items)
		same(t, name+"categories", get("sales-by-category").Totals["sales"], items)
		d, err := f.uc.Sales(ctx, 7, channel)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, name+"dashboard", d.Period.Revenue, want.total)
		if d.Period.Orders != int(want.orders) || len(d.TopProducts) != 1 {
			t.Errorf("%sdashboard = %+v", name, d)
		}
		eq(t, name+"top", d.TopProducts[0].Revenue, items)
	}

	if r := f.table("sales-by-product", "", 1); len(r.Rows) != 1 || r.Rows[0]["items"] != "11.5" || r.Rows[0]["orders"] != "2" {
		t.Errorf("products = %+v", r.Rows)
	}
	r := f.table("sales-transactions", "", 1)
	if len(r.Rows) != 3 || r.Rows[0]["channel"] != "store_return" || r.Rows[1]["channel"] != "store" || r.Rows[2]["channel"] != "online" {
		t.Errorf("transactions = %+v", r.Rows)
	}
	if r := f.table("sales-by-method", "", 1); len(r.Rows) != 1 || r.Rows[0]["provider"] != "store" || r.Rows[0]["method"] != "qris" || r.Rows[0]["total"] != "21000.00" {
		t.Errorf("methods = %+v", r.Rows)
	}
	if r := f.table("sales-cancelled", "", 1); r.Channeled != true {
		t.Error("cancelled sales have no channel")
	}

	p, err := f.uc.Profit(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Now.Orders != 2 {
		t.Errorf("orders = %d", p.Now.Orders)
	}
	eq(t, "goods", p.Now.Goods, 122000)
	eq(t, "discount", p.Now.Discount, 1000)
	eq(t, "cogs", p.Now.COGS, 70500)
	eq(t, "lost", p.Now.StockDifference, -1500)

	_, err = f.uc.Sales(ctx, 7, "pasar")
	var ae *apperror.AppError
	if !errors.As(err, &ae) || ae.BizCode != apperror.ValidationFailed {
		t.Errorf("unknown channel: %v", err)
	}
}

func TestStoreTables(t *testing.T) {
	f := setup(t)
	ani, budi, buyer := utils.NewID(), utils.NewID(), utils.NewID()
	f.exec("INSERT INTO admins (id, email, name, password_hash) VALUES (?, 'ani@b.c', 'Ani', ''), (?, 'budi@b.c', 'Budi', '')", ani, budi)
	f.exec("INSERT INTO customers (id, name, phone) VALUES (?, 'Toko Maju', '0812')", buyer)
	first, line := f.storeSale("posted", "2026-12-02 11:00:00", 2, 24000, 12000)
	second, _ := f.storeSale("posted", "2026-12-03 11:00:00", 1, 9000, 6000)
	f.storeSale("voided", "2026-12-03 12:00:00", 1, 77000, 1)
	f.storeSale("posted", "2026-11-30 23:59:59", 1, 55000, 1)
	f.exec("UPDATE store_sales SET posted_by = ? WHERE id IN (?, ?)", ani, first, second)
	f.exec("UPDATE store_sales SET customer_id = ? WHERE id = ?", buyer, first)
	// Listed at 30.000: 5.000 off the item and 1.000 off the sale.
	f.exec("UPDATE store_sale_lines SET unit_price = 15000, net_amount = 25000 WHERE id = ?", line)
	f.exec("UPDATE store_sale_lines SET unit_price = 10000, net_amount = 10000 WHERE store_sale_id = ?", second)
	f.storeReturn(first, line, "2026-12-05 09:00:00", "0.25", 3000, 1500, 1500)
	f.exec("UPDATE store_sale_returns SET created_by = ?", budi)

	r := f.table("sales-by-seller", "", 1)
	if len(r.Rows) != 2 || r.Rows[0]["seller"] != "Ani" || r.Rows[1]["seller"] != "Budi" || r.Rows[1]["average"] != "" {
		t.Fatalf("sellers = %+v", r.Rows)
	}
	for k, want := range map[string]int64{"entries": 2, "gross_sales": 33000, "returned_amount": 3000, "net": 30000, "cogs": 16500, "gross_profit": 13500} {
		same(t, "seller "+k, r.Totals[k], want)
	}
	r = f.table("sales-by-buyer", "", 1)
	if len(r.Rows) != 2 || r.Rows[0]["buyer"] != "Toko Maju" || r.Rows[1]["buyer"] != "" {
		t.Fatalf("buyers = %+v", r.Rows)
	}
	same(t, "buyer net", r.Rows[0]["net"], 21000)
	same(t, "unknown buyers", r.Rows[1]["net"], 9000)
	f.exec("UPDATE store_sales SET returned_amount = 3000 WHERE id = ?", first)
	r = f.table("top-customers", "", 1)
	if len(r.Rows) != 1 || r.Rows[0]["email"] != "" || r.Rows[0]["orders"] != "1" {
		t.Fatalf("top customers = %+v", r.Rows)
	}
	same(t, "bought in a store", r.Rows[0]["store"], 21000)
	f.exec("INSERT INTO point_entries (id, customer_id, store_sale_id, rate, year, points, created_at) VALUES (gen_random_uuid(), ?, ?, 10000, 2026, 3, '2026-12-02'), (gen_random_uuid(), ?, ?, 10000, 2026, -1, '2026-12-05')",
		buyer, first, buyer, first)
	if p := f.table("loyalty-points", "month", 1); len(p.Rows) != 1 || p.Rows[0]["orders"] != "1" || p.Rows[0]["points"] != "2" {
		t.Errorf("points = %+v", p.Rows)
	}

	r = f.table("sales-discounts", "", 1)
	if len(r.Rows) != 2 || r.Rows[1]["discount_share"] != "20.0" {
		t.Fatalf("discounts = %+v", r.Rows)
	}
	for k, want := range map[string]int64{"list_amount": 40000, "line_discount": 5000, "sale_discount": 2000, "discount": 7000} {
		same(t, "discounts "+k, r.Totals[k], want)
	}
	r = f.table("sales-returns", "", 1)
	if len(r.Rows) != 1 || r.Rows[0]["qty"] != "1.5" || r.Rows[0]["reason"] != "rusak" {
		t.Fatalf("returns = %+v", r.Rows)
	}
	same(t, "paid back", r.Totals["paid_back"], 3000)
	same(t, "written off", r.Totals["written_off"], 1500)

	f.order(entity.OrderPaid, "2026-12-04 10:00:00", 100000, 5000, 60000, nil)
	branches, summary := f.table("sales-by-branch", "", 1), f.table("sales-summary", "", 1)
	if len(branches.Rows) != 1 {
		t.Fatalf("branches = %+v", branches.Rows)
	}
	for k, v := range summary.Totals {
		if branches.Totals[k] != v {
			t.Errorf("branches %s = %s, want %s", k, branches.Totals[k], v)
		}
	}
}

func TestDocumentTables(t *testing.T) {
	f := setup(t)
	s := f.supplier("Sumber")
	f.purchase("2026-12-02", "posted", s, "2026-12-30", 50000, 20000, 0)
	f.purchase("2026-12-02", "voided", s, "2026-12-30", 90000, 0, 0)
	f.purchase("2026-11-02", "posted", s, "2026-12-30", 90000, 0, 0)
	r := f.table("purchases-transactions", "", 1)
	if len(r.Rows) != 1 || r.Rows[0]["payment"] != "credit" || r.Rows[0]["due_date"] != "2026-12-30" {
		t.Fatalf("purchases = %+v", r.Rows)
	}
	same(t, "remaining", r.Totals["remaining"], 30000)

	f.returned("2026-12-03", s, "reduce_debt", 8000, 7000)
	r = f.table("purchases-returns", "", 1)
	if len(r.Rows) != 1 || r.Rows[0]["settlement"] != "reduce_debt" {
		t.Fatalf("returns = %+v", r.Rows)
	}
	same(t, "difference", r.Totals["difference"], 1000)

	// A line undone by a reversal is not in the report.
	f.adjust("2026-12-04", "damage", -2, -2000)
	f.adjust("2026-12-05", "found", 3, 3000)
	var doc, line string
	f.get(&doc, "SELECT stock_adjustment_id FROM stock_adjustment_lines WHERE reason = 'found'")
	f.get(&line, "SELECT id FROM stock_adjustment_lines WHERE reason = 'found'")
	f.move("2026-12-05", "reversal", "stock_adjustment", doc, line, -3, -3000)
	r = f.table("stock-adjustments", "", 1)
	if len(r.Rows) != 1 || r.Rows[0]["reason"] != "damage" {
		t.Fatalf("adjustments = %+v", r.Rows)
	}
	same(t, "adjusted", r.Totals["value"], -2000)
}
