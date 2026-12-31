package driver_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/testsql"
	"sa-ecommerce/server/internal/utils"
)

// The events come from triggers, so this runs on a real, throwaway database:
// TEST_DATABASE_URL=postgres://...
func TestOrderEvents(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	root, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "events_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
	if _, err := root.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close()
		if _, err := root.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Log(err)
		}
		_ = root.Close()
	})
	m := migration.NewMigrator(db)
	migration.RegisterAll(m)
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}

	id, other := utils.NewID(), utils.NewID()
	for i, o := range []string{id, other} {
		if _, err := db.Exec(testsql.Checkout+`
INSERT INTO orders (id, order_no, status, contact_name, email, phone, courier_code, courier_name, courier_service,
	service_name, subtotal, shipping_cost, total, total_weight_gram, checkout_id, branch_id, expires_at)
VALUES ($1, $2, 'PAID', 'Budi', 'b@x.test', '0812', 'pickup', 'Ambil', 'PICKUP', '', 1000, 0, 1000, 1, `+testsql.OrderKeys+`, now())`,
			o, "SA-"+string(rune('A'+i))); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := driver.NewOrderEvents(u.String())
	changes, stop := events.Watch(id)
	defer stop()
	gone, stopGone := events.Watch(id)
	stopGone()
	all, stopAll := events.WatchAll()
	defer stopAll()
	go events.Run(ctx)

	expect := func(what string) {
		t.Helper()
		select {
		case _, ok := <-changes:
			if !ok {
				t.Fatalf("%s: closed", what)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no signal", what)
		}
	}
	quiet := func(what string) {
		t.Helper()
		select {
		case <-changes:
			t.Fatalf("%s: unexpected signal", what)
		case <-time.After(200 * time.Millisecond):
		}
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}

	hear := func(want string) {
		t.Helper()
		select {
		case got, ok := <-all:
			if !ok || got != want {
				t.Fatalf("all: %q (open %v), want %q", got, ok, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("all: nothing, want %q", want)
		}
	}

	expect("connected: look again")
	hear("")
	exec(`UPDATE orders SET status = 'PROCESSING' WHERE id = $1`, id)
	expect("status")
	exec(`UPDATE orders SET note = 'x' WHERE id = $1`, id)
	exec(`UPDATE orders SET status = 'PROCESSING' WHERE id = $1`, other)
	quiet("a note, or another order")
	exec(`INSERT INTO order_cancel_requests (order_id, reason) VALUES ($1, 'x')`, id)
	expect("cancel request")
	hear(id)
	hear(other)
	hear(id)
	placed := utils.NewID()
	exec(testsql.Checkout+`INSERT INTO orders (id, order_no, status, contact_name, email, phone, courier_code, courier_name, courier_service,
	service_name, subtotal, shipping_cost, total, total_weight_gram, checkout_id, branch_id, expires_at)
VALUES ($1, 'SA-N', 'PENDING_PAYMENT', 'Budi', 'b@x.test', '0812', 'pickup', 'Ambil', 'PICKUP', '', 1000, 0, 1000, 1, `+testsql.OrderKeys+`, now())`, placed)
	hear(placed)
	// Falling behind: the reader is told to look at everything again.
	for i := range 100 {
		exec(`UPDATE orders SET status = $2 WHERE id = $1`, other, []string{"PAID", "PROCESSING"}[i%2])
	}
	exec(`UPDATE orders SET status = 'SHIPPED' WHERE id = $1`, id)
	expect("shipped")
	for range 64 {
		hear(other)
	}
	hear("")

	// The listening connection drops: it comes back and says "look again".
	exec(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND query LIKE 'LISTEN%'`, name)
	expect("reconnected")

	select {
	case <-gone:
		t.Fatal("signal after stop")
	default:
	}
	cancel()
	select {
	case _, ok := <-changes:
		if ok {
			t.Fatal("signal instead of close")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not closed on shutdown")
	}
	late, _ := events.Watch(id)
	if _, ok := <-late; ok {
		t.Fatal("watching a stopped server")
	}
}
