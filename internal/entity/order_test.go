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
