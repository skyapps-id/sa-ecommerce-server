package order

import (
	"context"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
)

func cancelWith(reason string) usecase.CancelInput {
	return usecase.CancelInput{Reason: reason, RefundAccount: &usecase.RefundAccountInput{
		BankCode: "014", AccountNumber: "1234567890", AccountHolder: "BUDI"}}
}

func TestShopperCancelsPaidBeforePacking(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	placed := f.paidOrder("key-cancel-00000001", false)
	no, access := placed.Order.OrderNo, usecase.OrderAccess{Token: placed.AccessToken}
	if _, err := f.uc.Cancel(ctx, no, access, cancelWith(" ")); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("without a reason: %v", err)
	}
	if _, err := f.uc.Cancel(ctx, no, access, usecase.CancelInput{Reason: "Salah alamat"}); codeOf(err) != apperror.RefundAccountRequired {
		t.Fatalf("without a bank account: %v", err)
	}
	onHand := f.w.variants[f.v1].StockOnHand
	o, err := f.uc.Cancel(ctx, no, access, cancelWith("Salah alamat"))
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != entity.OrderCancelled || !o.NeedsRefund || o.CancelReason != "Salah alamat" || o.CancelRequest != nil ||
		o.RefundState() != entity.RefundReady {
		t.Fatalf("cancelled = %+v", o)
	}
	if got := f.w.variants[f.v1].StockOnHand; got != onHand+2 {
		t.Fatalf("on hand %d, want %d", got, onHand+2)
	}
	if h := lastHistory(f.w); h.Actor != entity.ActorCustomer || h.ToStatus != entity.OrderCancelled {
		t.Fatalf("history = %+v", h)
	}
}

// packedWithRequest is an order being packed whose shopper asked to cancel.
func (f *fixture) packedWithRequest(key string) (string, usecase.OrderAccess) {
	f.t.Helper()
	ctx := context.Background()
	placed := f.paidOrder(key, false)
	no, access := placed.Order.OrderNo, usecase.OrderAccess{Token: placed.AccessToken}
	if _, err := f.uc.Process(ctx, no, adminA); err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.uc.Cancel(ctx, no, access, cancelWith("")); codeOf(err) != apperror.ValidationFailed {
		f.t.Fatalf("ask without a reason: %v", err)
	}
	o, err := f.uc.Cancel(ctx, no, access, cancelWith("Berubah pikiran"))
	if err != nil {
		f.t.Fatal(err)
	}
	if o.Status != entity.OrderProcessing || o.NeedsRefund || !o.CancelWaiting() || o.CancelRequest.Reason != "Berubah pikiran" {
		f.t.Fatalf("asked = %+v, request %+v", o, o.CancelRequest)
	}
	return no, access
}

func TestCancelWhilePackingNeedsApproval(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	no, access := f.packedWithRequest("key-cancel-00000002")

	// Asking twice is harmless and leaves one history row.
	n := len(f.w.history)
	if _, err := f.uc.Cancel(ctx, no, access, cancelWith("Lagi")); err != nil || len(f.w.history) != n {
		t.Fatalf("ask twice: %v, %d rows", err, len(f.w.history)-n)
	}
	// It must not leave the store before the shopper has an answer.
	if _, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: "KLT1"}); codeOf(err) != apperror.CancelRequestPending {
		t.Fatalf("ship while waiting: %v", err)
	}
	onHand := f.w.variants[f.v1].StockOnHand
	o, err := f.uc.ApproveCancel(ctx, no, adminA, true)
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != entity.OrderCancelled || !o.NeedsRefund || o.CancelReason != "Berubah pikiran" ||
		o.CancelRequest.Status != entity.CancelApproved || o.CancelRequest.DecidedAt == nil {
		t.Fatalf("approved = %+v, request %+v", o, o.CancelRequest)
	}
	if got := f.w.variants[f.v1].StockOnHand; got != onHand+2 {
		t.Fatalf("on hand %d, want %d", got, onHand+2)
	}
	if _, err := f.uc.ApproveCancel(ctx, no, adminA, true); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("approve twice: %v", err)
	}
}

func TestRejectedCancelGoesOnAndIsFinal(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	no, access := f.packedWithRequest("key-cancel-00000003")
	if _, err := f.uc.RejectCancel(ctx, no, adminA, ""); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("reject without a reason: %v", err)
	}
	o, err := f.uc.RejectCancel(ctx, no, adminA, "Sudah dibungkus")
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != entity.OrderProcessing || o.CancelRequest.Status != entity.CancelRejected || o.CancelRequest.Answer != "Sudah dibungkus" {
		t.Fatalf("rejected = %+v, request %+v", o, o.CancelRequest)
	}
	if _, err := f.uc.Cancel(ctx, no, access, cancelWith("Tolong")); codeOf(err) != apperror.CancelRequestRejected {
		t.Fatalf("ask after a refusal: %v", err)
	}
	if _, err := f.uc.Ship(ctx, no, adminA, usecase.ShipInput{TrackingNo: "KLT1"}); err != nil {
		t.Fatalf("ship after a refusal: %v", err)
	}
	if _, err := f.uc.Cancel(ctx, no, access, cancelWith("Tolong")); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("cancel shipped: %v", err)
	}
}

func TestAdminCancelAnswersTheRequest(t *testing.T) {
	f := newFixture(t)
	no, _ := f.packedWithRequest("key-cancel-00000004")
	o, err := f.uc.AdminCancel(context.Background(), no, adminA, usecase.AdminCancelInput{Reason: "Stok rusak"})
	if err != nil || o.CancelRequest.Status != entity.CancelApproved || o.CancelReason != "Stok rusak" {
		t.Fatalf("admin cancel: %v %+v", err, o)
	}
}
