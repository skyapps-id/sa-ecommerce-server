package order

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
)

const bcaID = "00000000-0000-0000-0000-0000000000c1"

var bca = entity.CashAccount{ID: bcaID, Name: "Rekening BCA", Type: entity.CashTypeBank, BankName: "BCA",
	AccountNumber: "1234567890", AccountHolder: "TOKO SA", IsActive: true}

func (f *fixture) byTransfer(key string) (*entity.Order, usecase.OrderAccess) {
	f.t.Helper()
	f.banks.accounts = []entity.CashAccount{bca}
	in := f.input(key)
	in.PaymentMethod = entity.TransferMethod(bcaID)
	placed, err := f.uc.Place(context.Background(), in)
	if err != nil {
		f.t.Fatal(err)
	}
	access := usecase.OrderAccess{Token: placed.AccessToken}
	o, err := f.uc.Get(context.Background(), placed.Order.OrderNo, access)
	if err != nil {
		f.t.Fatal(err)
	}
	return o, access
}

func TestTransferIsConfirmedByStaff(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	o, access := f.byTransfer("key-transfer-0000001")
	p := o.Payment
	code := decimal.NewFromInt(int64(p.Transfer.UniqueCode))
	if p.Provider != entity.PaymentTransfer || !o.UniqueCode.Equal(code) || !o.Total.Equal(rp(143000).Sub(code)) ||
		!p.Amount.Equal(o.Total) || !o.Discount.Equal(code) {
		t.Fatalf("asked for %s of %s, code %s", p.Amount, o.Total, code)
	}
	if o, err := f.uc.SubmitTransfer(ctx, o.OrderNo, access, usecase.TransferProof{ContentType: "image/png", Image: []byte("x"), SenderName: " Siti  A "}); err != nil ||
		!o.Payment.UnderReview() || o.Payment.Transfer.SenderName != "Siti A" {
		t.Fatalf("submitted = %+v, %v", o, err)
	}
	// While the store looks nothing else may happen to the order.
	if _, err := f.uc.Cancel(ctx, o.OrderNo, access, usecase.CancelInput{}); codeOf(err) != apperror.TransferUnderReview {
		t.Errorf("shopper cancels: %v", err)
	}
	if _, err := f.uc.AdminCancel(ctx, o.OrderNo, "a", usecase.AdminCancelInput{Reason: "x"}); codeOf(err) != apperror.TransferUnderReview {
		t.Errorf("admin cancels: %v", err)
	}
	if _, err := f.uc.Pay(ctx, o.OrderNo, access, "SANDBOX_QRIS", "id"); codeOf(err) != apperror.TransferUnderReview {
		t.Errorf("pays another way: %v", err)
	}
	got, err := f.uc.ReceiveTransfer(ctx, o.OrderNo, "admin", nil)
	if err != nil || got.Status != entity.OrderPaid || got.Payment.Status != entity.PaymentPaid || !got.Payment.Surplus().IsZero() {
		t.Fatalf("received = %+v, %v", got, err)
	}
	if f.w.money[0] != "received "+p.Amount.String() {
		t.Errorf("money = %v", f.w.money)
	}
	if _, err := f.uc.ReceiveTransfer(ctx, o.OrderNo, "admin", nil); codeOf(err) != apperror.OrderInvalidTransition {
		t.Errorf("twice: %v", err)
	}
}

func TestTransferOfAnotherAmount(t *testing.T) {
	for name, c := range map[string]struct{ sent, total, code, surplus int64 }{
		"rounded up":  {143000, 143000, 0, 0},
		"too much":    {150000, 143000, 0, 7000},
		"a bit short": {140000, 140000, 3000, 0},
	} {
		f, ctx := newFixture(t), context.Background()
		o, _ := f.byTransfer("key-transfer-0000002")
		sent := rp(c.sent)
		got, err := f.uc.ReceiveTransfer(ctx, o.OrderNo, "admin", &sent)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !got.Total.Equal(rp(c.total)) || !got.UniqueCode.Equal(rp(c.code)) || !got.Payment.Amount.Equal(rp(c.total)) ||
			!got.Payment.PartOf(o.ID).Equal(rp(c.total)) || !got.Payment.Surplus().Equal(rp(c.surplus)) || got.Status != entity.OrderPaid {
			t.Errorf("%s: total %s, code %s, paid %s, surplus %s", name, got.Total, got.UniqueCode, got.Payment.Amount, got.Payment.Surplus())
		}
	}
	f := newFixture(t)
	o, _ := f.byTransfer("key-transfer-0000003")
	for _, bad := range []decimal.Decimal{rp(0), rp(-5), decimal.RequireFromString("10.5")} {
		if _, err := f.uc.ReceiveTransfer(context.Background(), o.OrderNo, "admin", &bad); codeOf(err) != apperror.ValidationFailed {
			t.Errorf("amount %s: %v", bad, err)
		}
	}
}

func TestRejectedTransferGetsNewTime(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	o, access := f.byTransfer("key-transfer-0000004")
	if _, err := f.uc.RejectTransfer(ctx, o.OrderNo, "admin", "Belum masuk"); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("nothing to reject yet: %v", err)
	}
	proof := usecase.TransferProof{ContentType: "image/png", Image: []byte("x")}
	if _, err := f.uc.SubmitTransfer(ctx, o.OrderNo, access, proof); err != nil {
		t.Fatal(err)
	}
	// It took the store longer than the order had.
	f.w.orders[o.ID].ExpiresAt = time.Now().Add(-time.Minute)
	got, err := f.uc.RejectTransfer(ctx, o.OrderNo, "admin", "Belum masuk")
	if err != nil || got.Payment.Transfer.Status != entity.TransferRejected || time.Until(got.ExpiresAt) < 50*time.Minute ||
		f.w.mails[len(f.w.mails)-1] != "transfer_rejected Belum masuk" {
		t.Fatalf("rejected = %+v, %v, mails %v", got, err, f.w.mails)
	}
	if got, err = f.uc.SubmitTransfer(ctx, o.OrderNo, access, proof); err != nil || !got.Payment.UnderReview() || got.Payment.Transfer.RejectReason != "" {
		t.Fatalf("sent again = %+v, %v", got, err)
	}
}

// Another way to pay gives the code back; the amount asked before stays taken.
func TestChangingFromTransfer(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	o, access := f.byTransfer("key-transfer-0000005")
	if p, err := f.uc.Pay(ctx, o.OrderNo, access, entity.TransferMethod(bcaID), "id"); err != nil || p.InvoiceNo != o.Payment.InvoiceNo {
		t.Fatalf("same method = %+v, %v", p, err)
	}
	p, err := f.uc.Pay(ctx, o.OrderNo, access, "SANDBOX_QRIS", "id")
	if err != nil || !p.Amount.Equal(rp(143000)) {
		t.Fatalf("by QRIS = %+v, %v", p, err)
	}
	if o, _ = f.uc.Get(ctx, o.OrderNo, access); !o.Total.Equal(rp(143000)) || !o.UniqueCode.IsZero() || !o.Discount.IsZero() {
		t.Fatalf("order after = %s, code %s", o.Total, o.UniqueCode)
	}
	if err := f.notify(p.InvoiceNo, "paid", 143000); err != nil {
		t.Fatal(err)
	}
}

// One transfer pays for parcels from two branches; the code is on one of them.
func TestTransferForTwoBranches(t *testing.T) {
	f, in := twoBranches(t)
	f.banks.accounts = []entity.CashAccount{bca}
	in.PaymentMethod = entity.TransferMethod(bcaID)
	placed, err := f.uc.Place(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	a, b := f.at(hqID), f.at(bdgID)
	code := a.UniqueCode.Add(b.UniqueCode)
	if code.LessThan(rp(100)) || !a.Total.Add(b.Total).Equal(rp(138500).Sub(code)) || a.UniqueCode.IsPositive() == b.UniqueCode.IsPositive() {
		t.Fatalf("totals %s + %s, codes %s and %s", a.Total, b.Total, a.UniqueCode, b.UniqueCode)
	}
	if _, err := f.uc.ReceiveTransfer(context.Background(), placed.Order.OrderNo, "admin", nil); err != nil {
		t.Fatal(err)
	}
	if f.at(hqID).Status != entity.OrderPaid || f.at(bdgID).Status != entity.OrderPaid {
		t.Error("both should be paid")
	}
}

func TestTransferOptions(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	if _, ok := f.uc.PaymentOptions(ctx).Find(entity.TransferMethod(bcaID)); ok {
		t.Error("offered while off")
	}
	f.banks.accounts = []entity.CashAccount{bca}
	if m, ok := f.uc.PaymentOptions(ctx).Find(entity.TransferMethod(bcaID)); !ok || m.Kind != payment.KindTransfer {
		t.Errorf("method = %+v, %v", m, ok)
	}
	if err := f.uc.enough(ctx, entity.TransferMethod(bcaID), rp(9999)); codeOf(err) != apperror.ValidationFailed {
		t.Errorf("small bill: %v", err)
	}
	// A store without any gateway sells by transfer alone.
	f.uc.Gateways = noGateway{}
	o, _ := f.byTransfer("key-transfer-0000006")
	if o.Payment == nil || o.Payment.Transfer == nil {
		t.Errorf("payment = %+v", o.Payment)
	}
}

type noGateway struct{}

func (noGateway) Options() payment.Options             { return payment.Options{} }
func (noGateway) For(string) (payment.Gateway, error)  { return nil, payment.ErrUnavailable }
func (noGateway) Named(string) (payment.Gateway, bool) { return nil, false }
func (noGateway) All() []payment.Gateway               { return nil }
