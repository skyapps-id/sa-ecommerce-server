package entity

import (
	"testing"

	"github.com/shopspring/decimal"
)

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
		{OrderPaid, OrderCancelled, ActorCustomer, true},
		{OrderProcessing, OrderCancelled, ActorCustomer, false},
		{OrderPaid, OrderCancelled, ActorAdmin, true},
		{OrderProcessing, OrderShipped, ActorAdmin, true},
		// Only one a driver brought back: see TestCODOrderCanMove.
		{OrderShipped, OrderCancelled, ActorAdmin, true},
		{OrderShipped, OrderCancelled, ActorCustomer, false},
		{OrderShipped, OrderCancelled, ActorDriver, false},
		{OrderConfirmed, OrderProcessing, ActorAdmin, true},
		{OrderConfirmed, OrderCancelled, ActorCustomer, true},
		{OrderConfirmed, OrderPaid, ActorSystem, false},
		{OrderShipped, OrderDelivered, ActorAdmin, true},
		{OrderShipped, OrderDelivered, ActorSystem, true},
		{OrderShipped, OrderDelivered, ActorCustomer, false},
		{OrderShipped, OrderCompleted, ActorCustomer, false},
		{OrderShipped, OrderCompleted, ActorSystem, false},
		{OrderProcessing, OrderDelivered, ActorAdmin, true},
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

// An order paid at the door leaves and arrives only with a driver.
func TestCODOrderCanMove(t *testing.T) {
	at := func(trip TripStatus, stop StopStatus) *OrderDelivery {
		return &OrderDelivery{TripStatus: trip, StopStatus: stop}
	}
	for _, c := range []struct {
		name     string
		delivery *OrderDelivery
		from, to OrderStatus
		actor    string
		want     bool
	}{
		{"by hand", nil, OrderProcessing, OrderShipped, ActorAdmin, false},
		{"by the driver", at(TripOnRoad, StopPending), OrderProcessing, OrderShipped, ActorDriver, true},
		{"marked arrived in the office", at(TripOnRoad, StopHeading), OrderShipped, OrderDelivered, ActorAdmin, false},
		{"handed over", at(TripOnRoad, StopHeading), OrderShipped, OrderDelivered, ActorDriver, true},
		{"cancelled while it is out", at(TripOnRoad, StopFailed), OrderShipped, OrderCancelled, ActorAdmin, false},
		{"cancelled when brought back", at(TripDone, StopFailed), OrderShipped, OrderCancelled, ActorAdmin, true},
	} {
		o := &Order{CourierCode: CourierStore, COD: true, Status: c.from, Delivery: c.delivery}
		if got := o.CanMove(c.to, c.actor); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if (&Order{CourierCode: "kilat", Status: OrderShipped}).CanMove(OrderCancelled, ActorAdmin) {
		t.Error("cancelled a parcel another courier has")
	}
}

func TestCODAllows(t *testing.T) {
	c := CODSettings{Enabled: true, MaxTotal: decimal.NewFromInt(100)}
	n := decimal.NewFromInt
	if !c.Allows(true, n(100)) || c.Allows(true, n(101)) || c.Allows(false, n(50)) || c.Allows(true, n(0)) {
		t.Error("cap, guests or nothing to pay")
	}
	c.Enabled = false
	if c.Allows(true, n(50)) {
		t.Error("switched off")
	}
}

func TestOrderCanMove(t *testing.T) {
	ship := &Order{CourierCode: "kilat"}
	pick := &Order{CourierCode: CourierPickup}
	cases := []struct {
		name string
		o    *Order
		from OrderStatus
		to   OrderStatus
		want bool
	}{
		{"courier ships", ship, OrderProcessing, OrderShipped, true},
		{"courier cannot skip shipping", ship, OrderProcessing, OrderDelivered, false},
		{"pick-up is never shipped", pick, OrderProcessing, OrderShipped, false},
		{"pick-up is collected", pick, OrderProcessing, OrderDelivered, true},
		{"pick-up still needs processing", pick, OrderPaid, OrderDelivered, false},
		{"cancel while processing", pick, OrderProcessing, OrderCancelled, true},
	}
	for _, c := range cases {
		c.o.Status = c.from
		if got := c.o.CanMove(c.to, ActorAdmin); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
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
