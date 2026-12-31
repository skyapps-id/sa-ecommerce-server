package container_test

import (
	"testing"

	"sa-ecommerce/server/internal/entity"
)

// One order that cannot be expired or completed must not hold up the others.
func TestDueOrdersPassOverAFailingOne(t *testing.T) {
	s := openShop(t)
	var ids []string
	for range 3 {
		placed, err := s.order()
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, placed.Order.ID)
	}
	bad := ids[0] // the longest due: always taken first
	status := func(id string) (st entity.OrderStatus) {
		s.get(&st, "SELECT status FROM orders WHERE id = ?", id)
		return st
	}
	held := func() (n int) {
		s.get(&n, "SELECT count(DISTINCT i.order_id) FROM order_item_allocations a JOIN order_items i ON i.id = a.order_item_id")
		return n
	}
	jam := func() {
		s.exec("CREATE OR REPLACE FUNCTION jam() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'jammed'; END $$")
		s.exec("CREATE TRIGGER jam BEFORE UPDATE OF status ON orders FOR EACH ROW WHEN (NEW.id = '" + bad + "') EXECUTE FUNCTION jam()")
	}
	check := func(what string, job func() (int, error), before, after entity.OrderStatus) {
		t.Helper()
		jam()
		if n, err := job(); n != 2 || err == nil {
			t.Fatalf("%s: %d done, error %v; want 2 and an error", what, n, err)
		}
		if status(bad) != before || status(ids[1]) != after || status(ids[2]) != after {
			t.Fatalf("%s: %s, %s, %s", what, status(bad), status(ids[1]), status(ids[2]))
		}
		if what == "expire" && held() != 1 {
			t.Fatalf("%d orders hold stock, want only the failing one", held())
		}
		s.exec("DROP TRIGGER jam ON orders")
		if n, err := job(); n != 1 || err != nil || status(bad) != after {
			t.Fatalf("%s again: %d, %v, %s", what, n, err, status(bad))
		}
	}

	for i, id := range ids {
		s.exec("UPDATE orders SET expires_at = now() - make_interval(hours => ?) WHERE id = ?", 9-i, id)
	}
	check("expire", func() (int, error) { return s.c.OrderUsecase.ExpireDue(ctx) }, entity.OrderPendingPayment, entity.OrderExpired)
	if held() != 0 {
		t.Fatal("stock still held after every order expired")
	}

	for i, id := range ids {
		s.exec("UPDATE orders SET status = 'DELIVERED', delivered_at = now() - make_interval(days => ?) WHERE id = ?", 90-i, id)
	}
	check("complete", func() (int, error) { return s.c.OrderUsecase.CompleteDue(ctx) }, entity.OrderDelivered, entity.OrderCompleted)
}
