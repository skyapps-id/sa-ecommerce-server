package container_test

import (
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/ports/usecase"
)

func TestShipmentStepsEndToEnd(t *testing.T) {
	s := openShop(t)
	placed, err := s.order()
	if err != nil {
		t.Fatal(err)
	}
	o := placed.Order
	if err := s.pay(o); err != nil {
		t.Fatal(err)
	}
	uc := s.c.OrderUsecase
	// Test orders are picked up at the store; send this one instead.
	s.exec(`UPDATE orders SET courier_code = 'kilat' WHERE id = ?`, o.ID)
	if _, err := uc.Process(ctx, o.OrderNo, s.admin); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Ship(ctx, o.OrderNo, s.admin, usecase.ShipInput{TrackingNo: "KLT1"}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	says := func(status string, at time.Time) {
		t.Helper()
		n, err := s.c.ShippingSandbox.Notify(shippingsandbox.Body{CourierCode: "kilat", TrackingNo: "KLT1",
			Status: status, Location: "Bandung", At: at})
		if err != nil {
			t.Fatal(err)
		}
		if err := uc.HandleShippingNotification(ctx, "sandbox", n); err != nil {
			t.Fatal(err)
		}
	}
	events := func() []entity.ShipmentEvent {
		t.Helper()
		got, err := uc.AdminGet(ctx, o.OrderNo)
		if err != nil {
			t.Fatal(err)
		}
		return got.Shipment.Events
	}
	// Late, repeated and out of order.
	says(entity.ShipmentOutForDelivery, at.Add(time.Minute))
	says(entity.ShipmentPickedUp, at)
	says(entity.ShipmentPickedUp, at)
	says("allocated", at)
	e := events()
	if len(e) != 2 || e[0].Status != entity.ShipmentOutForDelivery || e[1].Status != entity.ShipmentPickedUp || e[1].Location != "Bandung" {
		t.Fatalf("events = %+v", e)
	}
	// The number was wrong: those steps are another parcel's.
	if _, err := uc.UpdateTracking(ctx, o.OrderNo, s.admin, "KLT9"); err != nil {
		t.Fatal(err)
	}
	if e := events(); len(e) != 0 {
		t.Fatalf("after correcting the number: %+v", e)
	}
}
