package container_test

import (
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	repobooking "sa-ecommerce/server/internal/repository/booking"
	repopayment "sa-ecommerce/server/internal/repository/payment"
)

func TestCourierBookingEndToEnd(t *testing.T) {
	s := openShop(t)
	placed, err := s.order()
	if err != nil {
		t.Fatal(err)
	}
	o := placed.Order
	s.exec("INSERT INTO order_shipping_providers (order_id, provider, service_group) VALUES (?, 'sandbox', 'regular')", o.ID)
	pays := repopayment.NewRepository(s.db)
	now := clock.Now()
	open := func() int {
		t.Helper()
		l, err := pays.Unsettled(ctx, "sandbox", now.Add(-time.Hour), now.Add(time.Hour), now, 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	if n := open(); n != 1 {
		t.Fatalf("%d unsettled payments", n)
	}
	if err := s.pay(o); err != nil {
		t.Fatal(err)
	}
	if n := open(); n != 0 {
		t.Fatalf("%d unsettled payments after paying", n)
	}

	// Test orders are picked up at the store; send this one instead.
	s.exec(`UPDATE orders SET courier_code = 'kilat', courier_name = 'Kilat', courier_service = 'REG',
		shipping_address = '{"recipient_name":"Siti","phone":"0813","address_line":"Jl. B 2","region_code":"32.73.01.1001","postal_code":"40153"}' WHERE id = ?`, o.ID)
	s.exec(`INSERT INTO branch_shipping (branch_id, origin) VALUES (?, '{"contact_name":"Toko","phone":"0812","address_line":"Jl. A","region_code":"32.73.01.1001","postal_code":"40153"}')
		ON CONFLICT (branch_id) DO UPDATE SET origin = EXCLUDED.origin`, s.hq)
	uc := s.c.OrderUsecase
	if _, err := uc.Process(ctx, o.OrderNo, s.admin); err != nil {
		t.Fatal(err)
	}
	got, err := uc.BookCourier(ctx, o.OrderNo, s.admin)
	if err != nil || got.ShippingProvider != "sandbox" || got.ServiceGroup != "regular" || got.Booking == nil || got.Booking.Status != entity.BookingBooked || !got.Booking.Price.IsPositive() {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := uc.BookCourier(ctx, o.OrderNo, s.admin); bizCode(err) != apperror.CourierBooked {
		t.Fatalf("twice: %v", err)
	}
	if _, err := uc.CancelCourier(ctx, o.OrderNo, s.admin, "Belum siap"); err != nil {
		t.Fatal(err)
	}
	if got, err = uc.BookCourier(ctx, o.OrderNo, s.admin); err != nil || got.Booking.Reference != o.OrderNo+"-S2" {
		t.Fatalf("again: %+v, %v", got.Booking, err)
	}

	books := repobooking.NewRepository(s.db)
	claim := func() int {
		t.Helper()
		l, err := books.ClaimOpen(ctx, "sandbox", clock.Now().Add(-time.Minute), clock.Now().Add(-time.Hour), 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	if n := claim(); n != 0 {
		t.Fatalf("claimed %d just booked", n)
	}
	s.exec(`UPDATE shipment_bookings SET checked_at = now() - interval '1 hour'`)
	if a, b := claim(), claim(); a != 1 || b != 0 {
		t.Fatalf("claimed %d, then %d", a, b)
	}

	for _, status := range []string{entity.ShipmentPickedUp, "delivered"} {
		n, err := s.c.ShippingSandbox.Notify(shippingsandbox.Body{Ref: got.Booking.ProviderRef,
			TrackingNo: got.Booking.TrackingNo, Status: status, At: clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := uc.HandleShippingNotification(ctx, "sandbox", n); err != nil {
			t.Fatal(err)
		}
	}
	if got, err = uc.AdminGet(ctx, o.OrderNo); err != nil || got.Status != entity.OrderDelivered ||
		got.Shipment.TrackingNo != got.Booking.TrackingNo || len(got.Shipment.Events) != 1 {
		t.Fatalf("%+v, %+v, %v", got.Status, got.Shipment, err)
	}
}
