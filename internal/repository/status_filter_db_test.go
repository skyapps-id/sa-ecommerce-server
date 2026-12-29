package repository_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/repository/finance"
	"sa-ecommerce/server/internal/repository/order"
	"sa-ecommerce/server/internal/repository/product"
	"sa-ecommerce/server/internal/repository/purchasing"
	"sa-ecommerce/server/internal/repository/stockdoc"
	"sa-ecommerce/server/internal/utils"
)

// Every document list takes several statuses. The filters are SQL, so they run
// on a real, throwaway database: TEST_DATABASE_URL=postgres://...
func TestStatusFilters(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	root, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "status_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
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
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	want := func(what string, err error, got []string, names string) {
		t.Helper()
		slices.Sort(got)
		if err != nil || !slices.Equal(got, strings.Fields(names)) {
			t.Errorf("%s: %v (err %v), want %s", what, got, err, names)
		}
	}
	ctx := context.Background()

	wh := utils.NewID()
	exec("INSERT INTO warehouses (id, code, name) VALUES (?, 'T', 'T')", wh)
	for _, p := range []struct {
		number, status string
		total, paid    int
	}{{"DRAFT", "draft", 100, 0}, {"OWED", "posted", 100, 0}, {"PART", "posted", 100, 40}, {"PAID", "posted", 100, 100}, {"VOID", "voided", 100, 0}} {
		exec(`INSERT INTO purchases (id, number, warehouse_id, business_date, status, payment_type, total_amount, paid_amount)
			VALUES (?, ?, ?, '2026-12-01', ?, 'cash', ?, ?)`, utils.NewID(), p.number, wh, p.status, p.total, p.paid)
	}
	purchases := func(f entity.PurchaseFilter) ([]string, error) {
		f.Page, f.Limit = 1, 20
		out, err := purchasing.NewRepository(db).ListPurchases(ctx, f)
		if err != nil {
			return nil, err
		}
		var got []string
		for _, x := range out.Items {
			got = append(got, *x.Number)
		}
		return got, nil
	}
	for names, f := range map[string]entity.PurchaseFilter{
		"DRAFT OWED PAID PART VOID": {},
		"DRAFT VOID":                {Statuses: []entity.PurchaseStatus{entity.PurchaseDraft, entity.PurchaseVoided}},
		"OWED PART":                 {PayStatuses: []entity.PayStatus{entity.PayUnpaid, entity.PayPartial}},
		"PAID": {Statuses: []entity.PurchaseStatus{entity.PurchaseDraft, entity.PurchasePosted},
			PayStatuses: []entity.PayStatus{entity.PayPaid}},
	} {
		got, err := purchases(f)
		want("purchases", err, got, names)
	}

	for _, s := range []string{"PAID", "SHIPPED", "CANCELLED"} {
		exec(`INSERT INTO orders (id, order_no, status, contact_name, email, phone, courier_code, courier_name, courier_service,
				service_name, subtotal, shipping_cost, total, total_weight_gram, idempotency_key, expires_at)
			VALUES (?, ?, ?, 'A', 'a@example.test', '1', 'x', 'x', 'x', 'x', 1, 0, 1, 1, ?, ?)`,
			utils.NewID(), s, s, utils.NewID(), time.Now())
	}
	orders, _, err := order.NewRepository(db).ListAdmin(ctx, entity.AdminOrderFilter{Page: 1, Limit: 20,
		Statuses: []entity.OrderStatus{entity.OrderPaid, entity.OrderCancelled}})
	var got []string
	for _, o := range orders {
		got = append(got, o.OrderNo)
	}
	want("orders", err, got, "CANCELLED PAID")

	category := utils.NewID()
	exec("INSERT INTO categories (id, name, slug) VALUES (?, 'C', 'c')", category)
	for _, s := range []string{"active", "archived", "draft"} {
		exec("INSERT INTO products (id, name, slug, category_id, status) VALUES (?, ?, ?, ?, ?)", utils.NewID(), s, s, category, s)
	}
	products, err := product.NewRepository(db).FindAll(ctx, entity.ProductFilter{Page: 1, Limit: 20,
		Statuses: []entity.ProductStatus{entity.ProductDraft, entity.ProductArchived}})
	got = nil
	if err == nil {
		for _, p := range products.Items {
			got = append(got, p.Name)
		}
	}
	want("products", err, got, "archived draft")

	for _, s := range []string{"cancelled", "draft", "posted"} {
		exec(`INSERT INTO stock_opnames (id, number, warehouse_id, business_date, scope, status) VALUES (?, ?, ?, '2026-12-01', 'all', ?)`,
			utils.NewID(), s, wh, s)
	}
	docs := entity.StockDocFilter{Page: 1, Limit: 20, Statuses: []entity.DocStatus{entity.DocDraft, entity.DocPosted}}
	opnames, err := stockdoc.NewRepository(db).ListOpnames(ctx, docs)
	got = nil
	if err == nil {
		for _, d := range opnames.Items {
			got = append(got, *d.Number)
		}
	}
	want("opnames", err, got, "draft posted")

	account := utils.NewID()
	exec("INSERT INTO cash_accounts (id, code, name, type) VALUES (?, 'B', 'B', 'bank')", account)
	for _, s := range []string{"completed", "draft"} {
		exec(`INSERT INTO bank_reconciliations (id, number, cash_account_id, statement_date, opening_balance, statement_balance, status)
			VALUES (?, ?, ?, '2026-12-01', 0, 0, ?)`, utils.NewID(), s, account, s)
	}
	fin := finance.NewRepository(db)
	recs, err := fin.ListReconciliations(ctx, entity.ReconciliationFilter{Page: 1, Limit: 20,
		Statuses: []entity.ReconciliationStatus{entity.ReconciliationCompleted}})
	got = nil
	if err == nil {
		for _, r := range recs.Items {
			got = append(got, r.Number)
		}
	}
	want("reconciliations", err, got, "completed")

	// The other lists filter their status column the same way: their SQL must run.
	if _, err := purchasing.NewRepository(db).ListReturns(ctx, docs); err != nil {
		t.Error("purchase returns:", err)
	}
	if _, err := purchasing.NewRepository(db).ListPayments(ctx, entity.SupplierPaymentFilter{Page: 1, Limit: 20,
		Statuses: []entity.PaymentStatus{entity.PaymentPosted, entity.PaymentVoided}}); err != nil {
		t.Error("supplier payments:", err)
	}
	if _, err := fin.ListTransactions(ctx, entity.CashTransactionFilter{Page: 1, Limit: 20,
		Statuses: []entity.CashTxStatus{entity.CashTxPosted, entity.CashTxVoided}}); err != nil {
		t.Error("cash transactions:", err)
	}
	if _, err := fin.ListSettlements(ctx, entity.ClearingFilter{Page: 1, Limit: 20,
		Statuses: []entity.ClearingStatus{entity.ClearingPosted, entity.ClearingCancelled}}); err != nil {
		t.Error("payouts:", err)
	}
}
