package repository_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/customer"
	"sa-ecommerce/server/internal/repository/loyalty"
	"sa-ecommerce/server/internal/repository/order"
	"sa-ecommerce/server/internal/testsql"
	"sa-ecommerce/server/internal/utils"
)

func TestCustomersAndPoints(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]string{}
	for i, n := range []string{"ani", "budi", "citra"} {
		ids[n] = utils.NewID()
		exec("INSERT INTO customers (id, email, name, phone, created_at) VALUES (?, ?, ?, ?, ?)", ids[n], n+"@example.test", n,
			"08123"+n[:1], time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC))
	}
	addOrder := func(who, status string, total int) string {
		id := utils.NewID()
		exec(testsql.Checkout+`INSERT INTO orders (id, order_no, customer_id, status, contact_name, email, phone, courier_code, courier_name,
				courier_service, service_name, subtotal, shipping_cost, total, total_weight_gram, checkout_id, branch_id, expires_at)
			VALUES (?, ?, ?, ?, 'A', 'a@example.test', '1', 'x', 'x', 'x', 'x', ?, 0, ?, 1, `+testsql.OrderKeys+`, now())`,
			id, id, ids[who], status, total, total)
		return id
	}

	// Many orders of two customers complete at once, each reported twice.
	repo := loyalty.NewRepository(db)
	var wg sync.WaitGroup
	errs := make(chan error, 200)
	for i := range 40 {
		who := []string{"ani", "budi"}[i%2]
		id := addOrder(who, "COMPLETED", 1000)
		for range 2 {
			wg.Go(func() {
				errs <- db.Transaction(func(tx *gorm.DB) error {
					return repo.AddPoints(ctx, tx, entity.PointEntry{CustomerID: ids[who], OrderID: id, Year: 2026, Points: 5})
				})
			})
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		who        string
		year, want int
	}{{"ani", 2026, 100}, {"budi", 2026, 100}, {"citra", 2026, 0}, {"ani", 2027, 0}} {
		if n, err := repo.Points(ctx, ids[c.who], c.year); err != nil || n != c.want {
			t.Errorf("%s %d: %d points (err %v), want %d", c.who, c.year, n, err, c.want)
		}
	}
	exec("UPDATE customer_points SET points = 600 WHERE customer_id = ?", ids["budi"])

	customers := customer.NewRepository(db)
	hundred, fiveHundred := 100, 500
	low, mid, top := entity.PointRange{Max: &hundred}, entity.PointRange{Min: 100, Max: &fiveHundred}, entity.PointRange{Min: 500}
	for _, c := range []struct {
		name   string
		f      entity.CustomerFilter
		ranges []entity.PointRange
		want   []string
		more   bool
	}{
		{name: "all, newest first", want: []string{"citra", "budi", "ani"}},
		{name: "first page", f: entity.CustomerFilter{Limit: 2}, want: []string{"citra", "budi"}, more: true},
		{name: "second page", f: entity.CustomerFilter{Limit: 2, Page: 2}, want: []string{"ani"}},
		{name: "lowest tier has no row", ranges: []entity.PointRange{low}, want: []string{"citra"}},
		{name: "two tiers", ranges: []entity.PointRange{low, top}, want: []string{"citra", "budi"}},
		{name: "search within a tier", f: entity.CustomerFilter{Query: "example"}, ranges: []entity.PointRange{mid}, want: []string{"ani"}},
		{name: "by phone", f: entity.CustomerFilter{Query: "08123b"}, want: []string{"budi"}},
		{name: "wildcards are plain text", f: entity.CustomerFilter{Query: "%"}},
	} {
		f := c.f
		f.Page = max(f.Page, 1)
		if f.Limit == 0 {
			f.Limit = 20
		}
		rows, more, err := customers.ListAdmin(ctx, f, 2026, c.ranges)
		var got []string
		for _, r := range rows {
			got = append(got, r.Name)
			if (r.LastOrderAt == nil) != (r.Name == "citra") {
				t.Errorf("%s: last order of %s is %v", c.name, r.Name, r.LastOrderAt)
			}
		}
		if err != nil || !slices.Equal(got, c.want) || more != c.more {
			t.Errorf("%s: %v more %v (err %v), want %v %v", c.name, got, more, err, c.want, c.more)
		}
	}

	// Spending leaves out unpaid and cancelled orders.
	addOrder("citra", "PAID", 7000)
	addOrder("citra", "CANCELLED", 9000)
	addOrder("citra", "PENDING_PAYMENT", 9000)
	s, err := customers.Stats(ctx, ids["citra"])
	if err != nil || s.Orders != 1 || s.Spent.IntPart() != 7000 || s.LastOrderAt == nil {
		t.Errorf("stats %+v (err %v)", s, err)
	}
	list, _, err := order.NewRepository(db).ListAdmin(ctx, entity.AdminOrderFilter{CustomerID: ids["citra"], Page: 1, Limit: 20})
	if err != nil || len(list) != 3 {
		t.Errorf("citra's orders: %d (err %v)", len(list), err)
	}
	if _, err := customers.FindByID(ctx, utils.NewID()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("missing customer: %v", err)
	}
}
