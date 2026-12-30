package order

import (
	"context"
	"testing"

	"sa-ecommerce/server/internal/entity"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
)

func (f *fixture) courierSays(courier, tracking, status string) error {
	n, err := f.courier.Notify(shippingsandbox.Body{CourierCode: courier, TrackingNo: tracking, Status: status})
	if err != nil {
		f.t.Fatal(err)
	}
	return f.uc.HandleShippingNotification(context.Background(), "sandbox", n)
}

func TestCourierDelivers(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	no := f.paidOrder("key-courier-0000001", false).Order.OrderNo
	if _, err := f.uc.Process(ctx, no, adminA); err != nil {
		t.Fatal(err)
	}
	o, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: "KLT1"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.uc.FindByTracking(ctx, "sandbox", " klt 1 "); err != nil || got.OrderNo != no {
		t.Fatalf("find = %+v, %v", got, err)
	}

	status := func() entity.OrderStatus { return f.w.orders[o.ID].Status }
	if err := f.courierSays(o.CourierCode, "KLT1", "picked_up"); err != nil || status() != entity.OrderShipped {
		t.Fatalf("a step on the way: %v, %s", err, status())
	}
	if e := f.w.orders[o.ID].Shipment.Events; len(e) != 1 || e[0].Status != "picked_up" || e[0].Source != entity.ShipmentFromCourier || e[0].HappenedAt.IsZero() {
		t.Fatalf("events = %+v", e)
	}
	if err := f.courierSays("another", "KLT1", "delivered"); codeOf(err) != apperror.OrderNotFound {
		t.Fatalf("another courier's number: %v", err)
	}
	if err := f.courierSays(o.CourierCode, "KLT1", "delivered"); err != nil || status() != entity.OrderDelivered {
		t.Fatalf("delivered: %v, %s", err, status())
	}
	if h := lastHistory(f.w); h.Actor != entity.ActorSystem || h.ActorID != nil || h.Note != deliveredByCourier {
		t.Fatalf("history = %+v", h)
	}

	// Sent again: nothing more happens.
	n := len(f.w.history)
	if err := f.courierSays(o.CourierCode, "KLT1", "delivered"); err != nil || len(f.w.history) != n {
		t.Fatalf("repeat: %v, %d rows", err, len(f.w.history))
	}
}

func TestShippingNotificationChecks(t *testing.T) {
	f := newFixture(t)
	n, err := f.courier.Notify(shippingsandbox.Body{TrackingNo: "KLT1", Status: "delivered"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.uc.HandleShippingNotification(context.Background(), "other", n); codeOf(err) != apperror.NotFound {
		t.Fatalf("unknown provider: %v", err)
	}
	n.Header.Set(shippingsandbox.SignatureHeader, "00")
	if err := f.uc.HandleShippingNotification(context.Background(), "sandbox", n); codeOf(err) != apperror.ShippingSignatureInvalid {
		t.Fatalf("forged: %v", err)
	}
}

func TestStepsOfAStoreDelivery(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	no := f.paidOrder("key-courier-0000002", false).Order.OrderNo
	in := usecase.TrackInput{Status: entity.ShipmentOutForDelivery, Note: " Pak Budi "}
	if _, err := f.uc.Track(ctx, no, adminA, in); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("not shipped yet: %v", err)
	}
	if _, err := f.uc.Process(ctx, no, adminA); err != nil {
		t.Fatal(err)
	}
	o, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: "KLT2"})
	if err != nil {
		t.Fatal(err)
	}
	// A provider's courier reports for itself.
	if _, err := f.uc.Track(ctx, no, adminA, in); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("another courier's parcel: %v", err)
	}
	f.w.orders[o.ID].Shipment.CourierCode = entity.CourierStore
	if _, err := f.uc.Track(ctx, no, adminA, usecase.TrackInput{Status: "delivered"}); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("unknown step: %v", err)
	}
	if _, err := f.uc.Track(ctx, no, adminA, in); err != nil {
		t.Fatal(err)
	}
	e := f.w.orders[o.ID].Shipment.Events
	if len(e) != 1 || e[0].Note != "Pak Budi" || e[0].Source != entity.ShipmentFromAdmin || e[0].AdminID == nil {
		t.Fatalf("events = %+v", e)
	}
}

func TestClip(t *testing.T) {
	if got := clip("  Gudang\x00\n Bandung ", 10); got != "Gudang Ban" {
		t.Fatalf("clip = %q", got)
	}
}
