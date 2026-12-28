package entity

import "testing"

func TestCanTransition(t *testing.T) {
	cases := []struct {
		from, to OrderStatus
		actor    string
		want     bool
	}{
		{OrderPendingPayment, OrderPaid, ActorSystem, true},
		{OrderPendingPayment, OrderPaid, ActorCustomer, false},
		{OrderPendingPayment, OrderPaid, ActorAdmin, false},
		{OrderPendingPayment, OrderExpired, ActorSystem, true},
		{OrderPendingPayment, OrderCancelled, ActorCustomer, true},
		{OrderPendingPayment, OrderCancelled, ActorAdmin, true},
		{OrderPendingPayment, OrderShipped, ActorAdmin, false},
		{OrderPaid, OrderProcessing, ActorAdmin, true},
		{OrderPaid, OrderCancelled, ActorCustomer, false},
		{OrderPaid, OrderCancelled, ActorAdmin, true},
		{OrderProcessing, OrderShipped, ActorAdmin, true},
		{OrderShipped, OrderCancelled, ActorAdmin, false},
		{OrderShipped, OrderDelivered, ActorAdmin, true},
		{OrderDelivered, OrderCompleted, ActorSystem, true},
		{OrderDelivered, OrderCompleted, ActorCustomer, true},
		{OrderExpired, OrderPaid, ActorSystem, true},
		{OrderExpired, OrderPaid, ActorCustomer, false},
		{OrderCancelled, OrderPaid, ActorSystem, false},
		{OrderCancelled, OrderPendingPayment, ActorAdmin, false},
		{OrderCompleted, OrderCancelled, ActorAdmin, false},
	}
	for _, c := range cases {
		if got := CanTransition(c.from, c.to, c.actor); got != c.want {
			t.Errorf("%s -> %s by %s = %v, want %v", c.from, c.to, c.actor, got, c.want)
		}
	}
}

func TestOrderTabs(t *testing.T) {
	seen := map[OrderStatus]bool{}
	for _, tab := range OrderTabs {
		statuses, ok := tab.Statuses()
		if !ok || len(statuses) == 0 {
			t.Fatalf("tab %q has no statuses", tab)
		}
		for _, s := range statuses {
			if seen[s] {
				t.Fatalf("status %s in two tabs", s)
			}
			seen[s] = true
			if TabOf(s) != tab {
				t.Fatalf("TabOf(%s) = %q, want %q", s, TabOf(s), tab)
			}
		}
	}
	for s := range orderTransitions {
		if !seen[s] {
			t.Fatalf("status %s is in no tab", s)
		}
	}
	if _, ok := OrderTab("refund").Statuses(); ok {
		t.Fatal("unknown tab accepted")
	}
	if s, ok := TabAll.Statuses(); !ok || s != nil {
		t.Fatal("all tab must be unfiltered")
	}
}
