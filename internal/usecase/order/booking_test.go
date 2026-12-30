package order

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/usecase"
)

// flaky is the sandbox courier with answers of its own.
type flaky struct {
	*shippingsandbox.Carrier
	bookErr   error
	noNumber  bool
	cancelErr error
	events    []shipping.Event
	asked     []string
}

func (c *flaky) Book(ctx context.Context, req shipping.BookingRequest) (*shipping.Booking, error) {
	c.asked = append(c.asked, req.Reference)
	if c.bookErr != nil {
		return nil, c.bookErr
	}
	b, err := c.Carrier.Book(ctx, req)
	if c.noNumber && b != nil {
		b.TrackingNo = ""
	}
	return b, err
}
func (c *flaky) CancelBooking(context.Context, shipping.BookingRef, string) error { return c.cancelErr }
func (c *flaky) TrackBooking(context.Context, shipping.BookingRef) ([]shipping.Event, error) {
	return c.events, nil
}

// packed is an order being packed, with a courier the test controls.
func packed(t *testing.T, key string) (*fixture, *flaky, string) {
	t.Helper()
	f := newFixture(t)
	c := &flaky{Carrier: f.courier}
	f.uc.Carriers = shipping.Only(c)
	no := f.paidOrder(key, false).Order.OrderNo
	if _, err := f.uc.Process(context.Background(), no, adminA); err != nil {
		t.Fatal(err)
	}
	return f, c, no
}

func (f *fixture) order(no string) *entity.Order {
	f.t.Helper()
	o, err := f.uc.Orders.FindByNo(context.Background(), nil, no)
	if err != nil {
		f.t.Fatal(err)
	}
	return o
}

func (f *fixture) say(ev ...shipping.Event) {
	f.t.Helper()
	for i := range ev {
		if err := f.uc.courierEvent(context.Background(), "sandbox", &ev[i]); err != nil {
			f.t.Fatalf("%+v: %v", ev[i], err)
		}
	}
}

func TestBookedCourierShipsAndDelivers(t *testing.T) {
	f, _, no := packed(t, "key-booking-0000001")
	ctx := context.Background()
	o, err := f.uc.BookCourier(ctx, no, adminA)
	if err != nil || o.Status != entity.OrderProcessing || o.Booking.Status != entity.BookingBooked || o.Booking.TrackingNo == "" {
		t.Fatalf("%+v, %v", o, err)
	}
	if _, err := f.uc.BookCourier(ctx, no, adminA); codeOf(err) != apperror.CourierBooked {
		t.Fatalf("second booking: %v", err)
	}
	if got, err := f.uc.FindByTracking(ctx, "sandbox", o.Booking.TrackingNo); err != nil || got.OrderNo != no {
		t.Fatalf("find booked parcel: %v", err)
	}
	_, err = f.uc.AdminCancel(ctx, no, adminA, usecase.AdminCancelInput{Reason: "Habis"})
	if codeOf(err) != apperror.CourierBooked {
		t.Fatalf("order cancelled under the courier: %v", err)
	}

	mails := len(f.w.mails)
	f.say(shipping.Event{Ref: o.Booking.ProviderRef, Status: entity.ShipmentPickedUp})
	o2 := f.order(no)
	if o2.Status != entity.OrderShipped || o2.Shipment.TrackingNo != o.Booking.TrackingNo || len(o2.Shipment.Events) != 1 ||
		o2.Booking.Status != entity.BookingPickedUp || len(f.w.mails) != mails+1 {
		t.Fatalf("after pick-up: %+v, %+v", o2.Shipment, o2.Booking)
	}
	f.say(shipping.Event{Ref: o.Booking.ProviderRef, Status: shipping.StatusDelivered},
		shipping.Event{Ref: o.Booking.ProviderRef, Status: shipping.StatusDelivered})
	if o2 = f.order(no); o2.Status != entity.OrderDelivered || o2.Booking.Status != entity.BookingDelivered {
		t.Fatalf("after delivery: %s, %s", o2.Status, o2.Booking.Status)
	}
	// A late report does not turn it back.
	f.say(shipping.Event{Ref: o.Booking.ProviderRef, Status: shipping.StatusBooked})
	if o2 = f.order(no); o2.Booking.Status != entity.BookingDelivered {
		t.Fatalf("turned back to %s", o2.Booking.Status)
	}
}

func TestDeliveredWithoutPickupReport(t *testing.T) {
	f, _, no := packed(t, "key-booking-0000002")
	o, err := f.uc.BookCourier(context.Background(), no, adminA)
	if err != nil {
		t.Fatal(err)
	}
	f.say(shipping.Event{Reference: o.Booking.Reference, Status: shipping.StatusDelivered})
	if o = f.order(no); o.Status != entity.OrderDelivered || o.Shipment == nil {
		t.Fatalf("%s, %+v", o.Status, o.Shipment)
	}
}

func TestLostAnswerIsAskedAgainUnderTheSameReference(t *testing.T) {
	f, c, no := packed(t, "key-booking-0000003")
	ctx := context.Background()
	c.bookErr = errors.New("timeout")
	if _, err := f.uc.BookCourier(ctx, no, adminA); codeOf(err) != apperror.CourierUnavailable {
		t.Fatalf("lost answer: %v", err)
	}
	if _, err := f.uc.CancelCourier(ctx, no, adminA, "x"); codeOf(err) != apperror.CourierUnavailable {
		t.Fatalf("cancel an unknown booking: %v", err)
	}
	c.bookErr = nil
	if _, err := f.uc.BookCourier(ctx, no, adminA); codeOf(err) != apperror.CourierUnavailable || len(c.asked) != 1 {
		t.Fatalf("asked again while the first may still run: %v, %v", err, c.asked)
	}
	f.w.bookings[0].UpdatedAt = clock.Now().Add(-2 * time.Minute)
	if o, err := f.uc.BookCourier(ctx, no, adminA); err != nil || o.Booking.Status != entity.BookingBooked {
		t.Fatalf("again: %v", err)
	}
	if len(c.asked) != 2 || c.asked[0] != c.asked[1] || len(f.w.bookings) != 1 {
		t.Fatalf("references = %v", c.asked)
	}
}

func TestRefusedThenBookedAnew(t *testing.T) {
	f, c, no := packed(t, "key-booking-0000004")
	ctx := context.Background()
	c.bookErr = &shipping.Refusal{Reason: "Saldo tidak cukup"}
	_, err := f.uc.BookCourier(ctx, no, adminA)
	var app *apperror.AppError
	if codeOf(err) != apperror.CourierRefused || !errors.As(err, &app) || f.w.bookings[0].Error != "Saldo tidak cukup" {
		t.Fatalf("refused: %v, %+v", err, f.w.bookings[0])
	}
	c.bookErr = nil
	if o, err := f.uc.BookCourier(ctx, no, adminA); err != nil || o.Booking.Status != entity.BookingBooked {
		t.Fatalf("anew: %v", err)
	}
	if c.asked[0] == c.asked[1] {
		t.Fatalf("reused a refused reference: %v", c.asked)
	}
}

func TestCancelCourier(t *testing.T) {
	f, c, no := packed(t, "key-booking-0000005")
	ctx := context.Background()
	o, err := f.uc.BookCourier(ctx, no, adminA)
	if err != nil {
		t.Fatal(err)
	}
	c.cancelErr = &shipping.Refusal{Reason: "sudah diambil"}
	if _, err := f.uc.CancelCourier(ctx, no, adminA, "Belum siap"); codeOf(err) != apperror.CourierRefused || f.order(no).Booking.Status != entity.BookingBooked {
		t.Fatalf("refused: %v", err)
	}
	c.cancelErr = nil
	if got, err := f.uc.CancelCourier(ctx, no, adminA, "Belum siap"); err != nil || got.Booking.Status != entity.BookingCancelled || got.Status != entity.OrderProcessing {
		t.Fatalf("%+v, %v", got, err)
	}
	// The courier's own message about the cancelled one is old news.
	n := len(f.w.history)
	f.say(shipping.Event{Ref: o.Booking.ProviderRef, Status: shipping.StatusCancelled})
	if len(f.w.history) != n {
		t.Fatal("told twice")
	}
	if o, err := f.uc.BookCourier(ctx, no, adminA); err != nil || o.Booking.Status != entity.BookingBooked {
		t.Fatalf("another courier: %v", err)
	}
}

func TestCourierGivesUp(t *testing.T) {
	f, _, no := packed(t, "key-booking-0000006")
	o, err := f.uc.BookCourier(context.Background(), no, adminA)
	if err != nil {
		t.Fatal(err)
	}
	f.say(shipping.Event{Ref: o.Booking.ProviderRef, Status: shipping.StatusCancelled, Note: "Driver tidak ada"})
	o = f.order(no)
	if o.Status != entity.OrderProcessing || o.Booking.Status != entity.BookingCancelled || !f.uc.CourierBookable(o) {
		t.Fatalf("%s, %+v", o.Status, o.Booking)
	}
}

func TestNumberComesLater(t *testing.T) {
	f, c, no := packed(t, "key-booking-0000007")
	c.noNumber = true
	o, err := f.uc.BookCourier(context.Background(), no, adminA)
	if err != nil || o.Booking.TrackingNo != "" {
		t.Fatalf("%+v, %v", o.Booking, err)
	}
	ref := o.Booking.ProviderRef
	f.say(shipping.Event{Ref: ref, Status: entity.ShipmentPickedUp}, shipping.Event{Ref: ref, Status: entity.ShipmentInTransit, TrackingNo: "jne 77"})
	s := f.order(no).Shipment
	if s.TrackingNo != "JNE77" || len(s.Events) != 2 || s.Events[1].TrackingNo != "JNE77" {
		t.Fatalf("shipment = %+v", s)
	}
}

func TestPickupSettlesACancelRequest(t *testing.T) {
	f, _, no := packed(t, "key-booking-0000008")
	o, err := f.uc.BookCourier(context.Background(), no, adminA)
	if err != nil {
		t.Fatal(err)
	}
	f.w.orders[o.ID].CancelRequest = &entity.CancelRequest{OrderID: o.ID, Status: entity.CancelPending, Reason: "Salah"}
	f.say(shipping.Event{Ref: o.Booking.ProviderRef, Status: entity.ShipmentPickedUp})
	if o = f.order(no); o.Status != entity.OrderShipped || o.CancelRequest.Status != entity.CancelRejected {
		t.Fatalf("%s, %+v", o.Status, o.CancelRequest)
	}
}

func TestRefreshDoesNotRepeatSteps(t *testing.T) {
	f, c, no := packed(t, "key-booking-0000009")
	ctx := context.Background()
	o, err := f.uc.BookCourier(ctx, no, adminA)
	if err != nil {
		t.Fatal(err)
	}
	ref, now := o.Booking.ProviderRef, clock.Now()
	f.say(shipping.Event{Ref: ref, Status: entity.ShipmentPickedUp, At: now.Add(-time.Hour)})
	c.events = []shipping.Event{{Ref: ref, Status: shipping.StatusBooked, At: now.Add(-3 * time.Hour)},
		{Ref: ref, Status: entity.ShipmentPickedUp, Note: "Diambil", At: now.Add(-65 * time.Minute)},
		{Ref: ref, Status: entity.ShipmentInTransit, Note: "Gudang", At: now.Add(-10 * time.Minute)}}
	for range 2 {
		if o, err = f.uc.RefreshCourier(ctx, no); err != nil {
			t.Fatal(err)
		}
	}
	if got := o.Shipment.Events; len(got) != 2 || got[0].Status != entity.ShipmentInTransit {
		t.Fatalf("events = %+v", got)
	}
}

func TestNotBookable(t *testing.T) {
	f, _, no := packed(t, "key-booking-0000010")
	ctx := context.Background()
	id := f.order(no).ID
	f.w.orders[id].CourierCode = "old-provider"
	if _, err := f.uc.BookCourier(ctx, no, adminA); codeOf(err) != apperror.CourierNotBookable {
		t.Fatalf("courier of another provider: %v", err)
	}
	f.w.orders[id].CourierCode = entity.CourierStore
	if _, err := f.uc.BookCourier(ctx, no, adminA); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("store's own courier: %v", err)
	}
}

func TestBookingReference(t *testing.T) {
	if got := bookingReference("SA-261230-HJSQQ", 1); got != "SA-261230-HJSQQ-S1" {
		t.Error(got)
	}
	for _, no := range []string{"TOKO/2026/12/ONLINE/000123456", "A/1"} {
		got := bookingReference(no, 2)
		if len(got) > maxReference || got == bookingReference(no, 1) {
			t.Errorf("%s → %s", no, got)
		}
	}
}

// asker is the sandbox gateway that can also be asked.
type asker struct {
	payment.Gateway
	answers map[string]*payment.Event
	asked   []string
}

func (a *asker) CheckStatus(_ context.Context, invoice string) (*payment.Event, error) {
	a.asked = append(a.asked, invoice)
	if ev := a.answers[invoice]; ev != nil {
		return ev, nil
	}
	return nil, payment.ErrUnknownInvoice
}

func TestLostPaymentCallback(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	placed := f.place("key-paycheck-000001")
	p := f.w.payments[placed.Order.OrderNo+"-P1"]
	g := &asker{Gateway: f.gw, answers: map[string]*payment.Event{}}
	f.uc.Gateways = payment.Only(g)

	p.CreatedAt = clock.Now()
	if n, err := f.uc.CheckPayments(ctx); err != nil || n != 0 {
		t.Fatalf("asked too early: %d, %v", n, err)
	}
	p.CreatedAt = clock.Now().Add(-3 * time.Minute)
	for range 2 {
		if _, err := f.uc.CheckPayments(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(g.asked, []string{p.InvoiceNo}) {
		t.Fatalf("asked %v", g.asked)
	}
	f.uc.checks.last = nil
	g.answers[p.InvoiceNo] = &payment.Event{InvoiceNo: p.InvoiceNo, Status: payment.StatusPaid, Amount: rp(1), Method: "QRIS"}
	if _, _ = f.uc.CheckPayments(ctx); f.order(placed.Order.OrderNo).Status != entity.OrderPendingPayment {
		t.Fatal("a wrong amount paid the order")
	}
	f.uc.checks.last = nil
	g.answers[p.InvoiceNo].Amount = p.Amount
	if _, err := f.uc.CheckPayments(ctx); err != nil || f.order(placed.Order.OrderNo).Status != entity.OrderPaid {
		t.Fatalf("not paid: %v", err)
	}
	if n, _ := f.uc.CheckPayments(ctx); n != 0 {
		t.Fatal("asked about a paid order")
	}
}
