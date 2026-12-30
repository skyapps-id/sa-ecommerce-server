package order

import (
	"context"
	"errors"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/shipping"
)

// other is the sandbox carrier under another name.
type other struct{ *shippingsandbox.Carrier }

func (other) Name() string { return "other" }

// several are connected carriers; none is chosen for new orders.
type several []shipping.Carrier

func (several) Serving(string) string     { return "" }
func (s several) All() []shipping.Carrier { return s }
func (s several) Named(name string) (shipping.Carrier, bool) {
	for _, c := range s {
		if c.Name() == name {
			return c, true
		}
	}
	return nil, false
}

func TestOrderStaysWithItsCarrier(t *testing.T) {
	f, _, no := packed(t, "key-provider-000001")
	ctx := context.Background()
	id := f.order(no).ID
	if o := f.w.orders[id]; o.ShippingProvider != "sandbox" || o.ServiceGroup != entity.ServiceRegular {
		t.Fatalf("the order remembers %q, %q", o.ShippingProvider, o.ServiceGroup)
	}
	// Its carrier is gone, another has the same courier: not that one's price.
	f.uc.Carriers = several{other{f.courier}}
	if _, err := f.uc.BookCourier(ctx, no, adminA); codeOf(err) != apperror.CourierNotBookable {
		t.Fatalf("booked elsewhere: %v", err)
	}
	// Back, but no longer chosen for new orders.
	f.uc.Carriers = several{other{f.courier}, f.courier}
	o, err := f.uc.BookCourier(ctx, no, adminA)
	if err != nil || o.Booking.Provider != "sandbox" {
		t.Fatalf("%+v, %v", o, err)
	}
	if _, err := f.uc.CancelCourier(ctx, no, adminA, "Belum siap"); err != nil {
		t.Fatal(err)
	}
	// An order from before that record goes to whoever has the courier.
	f.w.orders[id].ShippingProvider = ""
	if o, err = f.uc.BookCourier(ctx, no, adminA); err != nil || o.Booking.Provider != "other" {
		t.Fatalf("%+v, %v", o, err)
	}
}

// vaGateway takes virtual accounts beside the sandbox.
type vaGateway struct{ payment.Gateway }

func (vaGateway) Name() string { return "bank" }

type split struct{ qris, va payment.Gateway }

func (s split) Options() payment.Options { return s.qris.Options() }
func (s split) For(method string) (payment.Gateway, error) {
	switch method {
	case "SANDBOX_QRIS":
		return s.qris, nil
	case "SANDBOX_VA_BCA":
		return s.va, nil
	}
	return nil, payment.ErrUnavailable
}
func (s split) All() []payment.Gateway { return []payment.Gateway{s.qris, s.va} }
func (s split) Named(name string) (payment.Gateway, bool) {
	for _, g := range s.All() {
		if g.Name() == name {
			return g, true
		}
	}
	return nil, false
}

func TestEachKindOfPaymentHasItsGateway(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	qris := &asker{Gateway: f.gw, answers: map[string]*payment.Event{}}
	va := &asker{Gateway: vaGateway{f.gw}, answers: map[string]*payment.Event{}}
	f.uc.Gateways = split{qris, va}
	in := f.input("key-provider-000002")
	in.PaymentMethod = "SANDBOX_VA_BCA"
	placed, err := f.uc.Place(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	p := f.w.payments[placed.Order.OrderNo+"-P1"]
	if p.Provider != "bank" {
		t.Fatalf("the VA went to %s", p.Provider)
	}
	if _, _, err := f.uc.FindPayment(ctx, "sandbox", p.InvoiceNo); codeOf(err) != apperror.OrderNotFound {
		t.Fatalf("found at the other gateway: %v", err)
	}
	// Only its own gateway is asked, and believed.
	p.CreatedAt = clock.Now().Add(-3 * time.Minute)
	va.answers[p.InvoiceNo] = &payment.Event{InvoiceNo: p.InvoiceNo, Status: payment.StatusPaid, Amount: p.Amount}
	if _, err := f.uc.CheckPayments(ctx); err != nil || len(qris.asked) != 0 || len(va.asked) != 1 ||
		f.order(placed.Order.OrderNo).Status != entity.OrderPaid {
		t.Fatalf("asked %v and %v: %v", qris.asked, va.asked, err)
	}
	if err := f.uc.HandlePaymentNotification(ctx, "nobody", payment.Notification{}); err == nil || errors.Is(err, payment.ErrUnavailable) {
		t.Fatalf("unknown provider: %v", err)
	}
}
