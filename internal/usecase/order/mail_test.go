package order

import (
	"context"
	"slices"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/usecase"
)

func TestShopperIsEmailed(t *testing.T) {
	ctx := context.Background()
	want := func(f *fixture, mails ...string) {
		t.Helper()
		if !slices.Equal(f.w.mails, mails) {
			t.Fatalf("mails = %q, want %q", f.w.mails, mails)
		}
	}

	f := newFixture(t)
	o := f.place("key-mail-0000000001").Order
	want(f, "order_placed en")
	if err := f.notify(o.OrderNo+"-P1", "paid", 143000); err != nil {
		t.Fatal(err)
	}
	if err := f.notify(o.OrderNo+"-P1", "paid", 143000); err != nil {
		t.Fatal(err)
	}
	want(f, "order_placed en", "order_paid")
	if _, err := f.uc.Process(ctx, o.OrderNo, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.uc.Ship(ctx, o.OrderNo, "admin", usecase.ShipInput{TrackingNo: "JNE1"}); err != nil {
		t.Fatal(err)
	}
	want(f, "order_placed en", "order_paid", string(entity.EmailOrderShipped))

	f = newFixture(t)
	o = f.place("key-mail-0000000001").Order
	if _, err := f.uc.AdminCancel(ctx, o.OrderNo, "admin", usecase.AdminCancelInput{Reason: "Habis"}); err != nil {
		t.Fatal(err)
	}
	// Money for it still comes in.
	if err := f.notify(o.OrderNo+"-P1", "paid", 143000); err != nil {
		t.Fatal(err)
	}
	if _, err := f.uc.RefundDone(ctx, o.OrderNo, "admin", entity.OrderRefundInput{Via: "gateway"}); err != nil {
		t.Fatal(err)
	}
	want(f, "order_placed en", "order_cancelled", "refund_due", "refund_sent 143000")
}
