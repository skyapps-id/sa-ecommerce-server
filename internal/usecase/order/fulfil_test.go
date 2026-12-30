package order

import (
	"context"
	"strings"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
)

const adminA = "00000000-0000-0000-0000-00000000a001"

// paidOrder places and pays an order by courier (or pick-up).
func (f *fixture) paidOrder(key string, pickup bool) *usecase.PlacedOrder {
	f.t.Helper()
	in := f.input(key)
	if pickup {
		in.Destination = usecase.Destination{}
		in.CourierCode, in.ServiceCode, in.ExpectedTotal = entity.CourierPickup, "PICKUP", rp(125000)
	}
	placed, err := f.uc.Place(context.Background(), in)
	if err != nil {
		f.t.Fatalf("place: %v", err)
	}
	if err := f.notify(placed.Order.OrderNo+"-P1", payment.StatusPaid, placed.Order.Total.IntPart()); err != nil {
		f.t.Fatalf("pay: %v", err)
	}
	return placed
}

func lastHistory(w *world) entity.OrderStatusHistory { return w.history[len(w.history)-1] }

func TestFulfilByCourier(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	no := f.paidOrder("key-fulfil-00000001", false).Order.OrderNo

	// Not yet processed: cannot ship.
	if _, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: "KLT1"}); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("ship before process: %v", err)
	}
	if _, err := f.uc.Process(ctx, no, adminA); err != nil {
		t.Fatal(err)
	}
	if h := lastHistory(f.w); h.ToStatus != entity.OrderProcessing || h.Actor != entity.ActorAdmin || *h.ActorID != adminA {
		t.Fatalf("history = %+v", h)
	}
	// A courier order needs a tracking number, in a sane shape.
	if _, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{}); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("ship without tracking: %v", err)
	}
	if _, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: "KLT<1>"}); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("ship with odd tracking: %v", err)
	}
	o, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: " klt 2612 280001 "})
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != entity.OrderShipped || o.ShippedAt == nil || o.Shipment == nil ||
		o.Shipment.TrackingNo != "KLT2612280001" || o.Shipment.CourierCode != "kilat" {
		t.Fatalf("shipped order = %+v, shipment %+v", o, o.Shipment)
	}
	// Shipped: no longer cancellable by the admin.
	if _, err := f.uc.AdminCancel(ctx, no, adminA, usecase.AdminCancelInput{Reason: "x"}); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("cancel shipped: %v", err)
	}
	o, err = f.uc.UpdateTracking(ctx, no, adminA, "KLT2612280002")
	if err != nil || o.Shipment.TrackingNo != "KLT2612280002" {
		t.Fatalf("update tracking: %v %+v", err, o.Shipment)
	}
	if h := lastHistory(f.w); h.ToStatus != entity.OrderShipped || *h.FromStatus != entity.OrderShipped {
		t.Fatalf("tracking edit history = %+v", h)
	}
	o, err = f.uc.Deliver(ctx, no, adminA)
	if err != nil || o.Status != entity.OrderDelivered || o.DeliveredAt == nil {
		t.Fatalf("deliver: %v %+v", err, o)
	}
	if _, err := f.uc.UpdateTracking(ctx, no, adminA, "X1"); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("tracking after delivery: %v", err)
	}
}

func TestStoreCourierShipsWithoutTracking(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	placed := f.paidOrder("key-fulfil-00000002", false)
	f.w.orders[placed.Order.ID].CourierCode = entity.CourierStore
	no := placed.Order.OrderNo
	if _, err := f.uc.Process(ctx, no, adminA); err != nil {
		t.Fatal(err)
	}
	o, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{})
	if err != nil || o.Shipment == nil || o.Shipment.TrackingNo != "" {
		t.Fatalf("store courier ship: %v %+v", err, o)
	}
}

func TestPickupIsCollectedNotShipped(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	no := f.paidOrder("key-fulfil-00000003", true).Order.OrderNo
	if _, err := f.uc.Deliver(ctx, no, adminA); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("collect before prepared: %v", err)
	}
	if _, err := f.uc.Process(ctx, no, adminA); err != nil {
		t.Fatal(err)
	}
	if _, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: "X"}); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("ship pick-up: %v", err)
	}
	o, err := f.uc.Deliver(ctx, no, adminA)
	if err != nil || o.Status != entity.OrderDelivered || o.Shipment != nil {
		t.Fatalf("collected: %v %+v", err, o)
	}
}

func TestAdminCancelPaidFlagsRefund(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	no := f.paidOrder("key-fulfil-00000004", false).Order.OrderNo
	if _, err := f.uc.AdminCancel(ctx, no, adminA, usecase.AdminCancelInput{Reason: "  "}); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("cancel without reason: %v", err)
	}
	onHand := f.w.variants[f.v1].StockOnHand // 3 after the sale
	o, err := f.uc.AdminCancel(ctx, no, adminA, usecase.AdminCancelInput{Reason: "Stok rusak", Restock: true})
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != entity.OrderCancelled || !o.NeedsRefund || o.CancelReason != "Stok rusak" {
		t.Fatalf("cancelled = %+v", o)
	}
	if got := f.w.variants[f.v1].StockOnHand; got != onHand+2 {
		t.Fatalf("restock: on hand %d, want %d", got, onHand+2)
	}
	last := f.w.movements[len(f.w.movements)-1]
	if last != "restock" {
		t.Fatalf("movement = %+v", last)
	}

	done := entity.OrderRefundInput{Via: entity.RefundAccount, Note: "Transfer BCA"}
	if _, err := f.uc.RefundDone(ctx, no, adminA, done); codeOf(err) != apperror.RefundAccountRequired {
		t.Fatalf("refund to nowhere: %v", err)
	}
	account := usecase.RefundAccountInput{BankCode: "014", AccountNumber: "1234567890", AccountHolder: "BUDI"}
	if _, err := f.uc.AdminSetRefundAccount(ctx, no, adminA, account); err != nil {
		t.Fatal(err)
	}
	if o, err = f.uc.RejectRefundAccount(ctx, no, adminA, "Nama tidak cocok"); err != nil || o.RefundState() != entity.RefundWaitingAccount {
		t.Fatalf("reject: %v %+v", err, o)
	}
	if _, err := f.uc.RefundDone(ctx, no, adminA, done); codeOf(err) != apperror.RefundAccountRequired {
		t.Fatalf("refund to a refused account: %v", err)
	}
	if o, err = f.uc.AdminSetRefundAccount(ctx, no, adminA, account); err != nil || o.RefundState() != entity.RefundReady {
		t.Fatalf("give another: %v %+v", err, o)
	}
	o, err = f.uc.RefundDone(ctx, no, adminA, done)
	if err != nil || o.NeedsRefund {
		t.Fatalf("refund done: %v %+v", err, o)
	}
	if h := lastHistory(f.w); h.Note != "refund done: Rp 143.000 (Rekening BCA → BCA •••• 7890 (BUDI)): Transfer BCA" {
		t.Fatalf("history = %+v", h)
	}
	if got := strings.Join(f.w.money, ", "); got != "received 143000, refund 143000" {
		t.Fatalf("cash book = %q", got)
	}
	if _, err := f.uc.RefundDone(ctx, no, adminA, entity.OrderRefundInput{}); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("refund twice: %v", err)
	}
}

func TestAdminCancelPaidKeepsStockUnlessAsked(t *testing.T) {
	f := newFixture(t)
	no := f.paidOrder("key-fulfil-00000005", false).Order.OrderNo
	onHand := f.w.variants[f.v1].StockOnHand
	if _, err := f.uc.AdminCancel(context.Background(), no, adminA, usecase.AdminCancelInput{Reason: "Pembeli minta batal"}); err != nil {
		t.Fatal(err)
	}
	if f.w.variants[f.v1].StockOnHand != onHand {
		t.Fatal("stock changed without restock")
	}
}

func TestAdminCancelUnpaidReleases(t *testing.T) {
	f := newFixture(t)
	placed := f.place("key-fulfil-00000006")
	o, err := f.uc.AdminCancel(context.Background(), placed.Order.OrderNo, adminA, usecase.AdminCancelInput{Reason: "Duplikat"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != entity.OrderCancelled || o.NeedsRefund || f.w.variants[f.v1].StockReserved != 0 {
		t.Fatalf("cancelled unpaid = %+v", o)
	}
}

func TestShopperConfirmsReceipt(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	placed := f.paidOrder("key-fulfil-00000007", false)
	no, access := placed.Order.OrderNo, usecase.OrderAccess{Token: placed.AccessToken}
	if _, err := f.uc.Complete(ctx, no, access); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("complete before shipping: %v", err)
	}
	if _, err := f.uc.Process(ctx, no, adminA); err != nil {
		t.Fatal(err)
	}
	if _, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: "KLT9"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.uc.Complete(ctx, no, usecase.OrderAccess{Token: "nope"}); codeOf(err) != apperror.OrderNotFound {
		t.Fatalf("complete with a wrong token: %v", err)
	}
	if _, err := f.uc.Complete(ctx, no, access); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("complete while the parcel is on its way: %v", err)
	}
	if _, err := f.uc.Deliver(ctx, no, adminA); err != nil {
		t.Fatal(err)
	}
	o, err := f.uc.Complete(ctx, no, access)
	if err != nil || o.Status != entity.OrderCompleted || o.DeliveredAt == nil || o.CompletedAt == nil {
		t.Fatalf("complete: %v %+v", err, o)
	}
	if h := lastHistory(f.w); h.Actor != entity.ActorCustomer || *h.FromStatus != entity.OrderDelivered {
		t.Fatalf("history = %+v", h)
	}
	if len(f.w.awarded) != 1 || f.w.awarded[0] != no {
		t.Fatalf("awarded = %v", f.w.awarded)
	}
}

func TestCompleteDueAfterThreeDays(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	no := f.paidOrder("key-fulfil-00000008", false).Order.OrderNo
	for _, step := range []func() error{
		func() error { _, err := f.uc.Process(ctx, no, adminA); return err },
		func() error { _, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: "KLT1"}); return err },
		func() error { _, err := f.uc.Deliver(ctx, no, adminA); return err },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := f.uc.CompleteDue(ctx); err != nil || n != 0 {
		t.Fatalf("completed too early: %d %v", n, err)
	}
	defer clock.Set(nil)
	clock.Set(func() time.Time { return time.Now().Add(72*time.Hour + time.Minute) })
	if n, err := f.uc.CompleteDue(ctx); err != nil || n != 1 {
		t.Fatalf("complete due: %d %v", n, err)
	}
	o, _ := f.uc.AdminGet(ctx, no)
	if o.Status != entity.OrderCompleted {
		t.Fatalf("status = %s", o.Status)
	}
	if h := lastHistory(f.w); h.Actor != entity.ActorSystem {
		t.Fatalf("history = %+v", h)
	}
	if len(f.w.awarded) != 1 || f.w.awarded[0] != no {
		t.Fatalf("awarded = %v", f.w.awarded)
	}
}

func TestCleanTracking(t *testing.T) {
	for in, want := range map[string]string{"": "", " jne 123 ": "JNE123", "JP-12/34.5": "JP-12/34.5"} {
		if got, err := cleanTracking(in); err != nil || got != want {
			t.Errorf("cleanTracking(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"A<B", "ÄBC", string(make([]byte, 51))} {
		if _, err := cleanTracking(bad); err == nil {
			t.Errorf("cleanTracking(%q) accepted", bad)
		}
	}
}
