package mail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/mail"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

type fakeRepo struct {
	repository.MailRepository
	due   []entity.Email
	saved []entity.Email
}

func (f *fakeRepo) Claim(context.Context, time.Time, time.Time, int) ([]entity.Email, error) {
	out := f.due
	f.due = nil
	return out, nil
}
func (f *fakeRepo) Finish(_ context.Context, e *entity.Email) error {
	f.saved = append(f.saved, *e)
	return nil
}

type fakeOrders struct {
	repository.OrderRepository
	o *entity.Order
	// more are the other orders of its checkout.
	more []*entity.Order
}

func (f fakeOrders) Head(context.Context, string) (*entity.Order, error) { return f.o, nil }
func (f fakeOrders) FindByNo(_ context.Context, _ *gorm.DB, no string) (*entity.Order, error) {
	for _, o := range f.more {
		if o.OrderNo == no {
			return o, nil
		}
	}
	return f.o, nil
}
func (fakeOrders) AccessToken(*entity.Order) string { return "tok" }
func (fakeOrders) PaymentOptions(context.Context) payment.Options {
	return payment.Options{Methods: []payment.Method{{Code: "VA", Name: "BCA Virtual Account"}}}
}

type fakeStore struct {
	usecase.StoreUsecase
	p entity.StoreProfile
}

func (f fakeStore) Profile(context.Context) (*entity.StoreProfile, error) { return &f.p, nil }

type fakeSender struct {
	err  error
	sent []mail.Message
}

func (*fakeSender) Name() string { return "fake" }
func (f *fakeSender) Send(_ context.Context, m mail.Message) error {
	if f.err == nil {
		f.sent = append(f.sent, m)
	}
	return f.err
}

func ptr[T any](v T) *T { return &v }

func order() *entity.Order {
	return &entity.Order{ID: "o1", OrderNo: "SA-1", Status: entity.OrderPendingPayment, ContactName: "Budi Santoso",
		CourierCode: "jne", CourierName: "JNE", ServiceName: "Reguler", CancelReason: "Stok <rusak>",
		Address:  &entity.OrderAddress{District: "Coblong", City: "Kota Bandung", Province: "Jawa Barat"},
		Subtotal: decimal.NewFromInt(125000), ShippingCost: decimal.NewFromInt(18000), Discount: decimal.NewFromInt(5000),
		Total: decimal.NewFromInt(138000), ExpiresAt: time.Date(2026, 12, 30, 7, 5, 0, 0, time.UTC),
		Items:    []entity.OrderItem{{ProductName: "Kaos & Celana", VariantLabel: "M", Quantity: 2, LineTotal: decimal.NewFromInt(125000)}},
		Payment:  &entity.Payment{Method: ptr("VA"), CodeKind: "va", Code: "9901888152733622", Status: entity.PaymentPending},
		Shipment: &entity.Shipment{TrackingNo: "JNE123"}}
}

type fixture struct {
	uc     *Usecase
	repo   *fakeRepo
	sender *fakeSender
	o      *entity.Order
}

func setup() *fixture {
	f := &fixture{repo: &fakeRepo{}, sender: &fakeSender{}, o: order()}
	f.uc = NewUsecase(Deps{Repo: f.repo, OrderRepo: fakeOrders{o: f.o}, Orders: fakeOrders{}, Sender: f.sender,
		Store: fakeStore{p: entity.StoreProfile{Name: "Toko\nBudi", Email: "cs@toko.id", ThemeColor: "#fde047"}}},
		Config{FromEmail: "no-reply@toko.id", FrontURL: "http://shop.test/"})
	return f
}

func (f *fixture) send(t *testing.T, e entity.Email) entity.Email {
	t.Helper()
	e.ID, e.OrderID, e.ToEmail = "e1", ptr("o1"), "budi@mail.id"
	e.Attempts++
	f.repo.due = []entity.Email{e}
	if n, err := f.uc.Deliver(context.Background()); n != 1 || err != nil {
		t.Fatalf("deliver = %d, %v", n, err)
	}
	return f.repo.saved[len(f.repo.saved)-1]
}

func TestOrderEmails(t *testing.T) {
	for _, c := range []struct {
		kind    entity.EmailKind
		change  func(o *entity.Order)
		detail  string
		subject string
		has     []string
	}{
		{entity.EmailOrderPlaced, nil, "", "Pesanan menunggu pembayaran · SA-1",
			[]string{"Halo Budi Santoso,", "30 Desember 2026, 14.05 WIB", "9901 8881 5273 3622", "BCA Virtual Account", "Rp 138.000", "-Rp 5.000", "Bayar Sekarang"}},
		{entity.EmailOrderPlaced, func(o *entity.Order) { o.Status, o.COD = entity.OrderConfirmed, true }, "",
			"Pesanan diterima, bayar di tempat · SA-1", []string{"tunai atau QRIS", "Bayar saat sampai", "Rp 138.000", "Lihat Pesanan"}},
		{entity.EmailOrderPaid, func(o *entity.Order) { o.Status, o.COD = entity.OrderDelivered, true }, "", "Pembayaran diterima · SA-1",
			[]string{"Pembayaran di tempat"}},
		{entity.EmailOrderPaid, func(o *entity.Order) {
			o.Status, o.Invoice = entity.OrderPaid, &entity.Invoice{Number: "INV-9"}
		}, "", "Pembayaran diterima · SA-1", []string{"INV-9", "JNE Reguler", "Rp 18.000"}},
		{entity.EmailOrderShipped, func(o *entity.Order) { o.Status = entity.OrderShipped }, "", "Pesanan dalam pengiriman · SA-1",
			[]string{"JNE123", "Coblong, Kota Bandung, Jawa Barat"}},
		{entity.EmailOrderCancelled, func(o *entity.Order) { o.Status = entity.OrderExpired }, "", "Pesanan dibatalkan karena belum dibayar · SA-1", nil},
		{entity.EmailOrderCancelled, func(o *entity.Order) { o.Status, o.NeedsRefund = entity.OrderCancelled, true }, "", "Pesanan dibatalkan · SA-1",
			[]string{"Stok <rusak>", "Isi Rekening Refund"}},
		{entity.EmailOrderCancelled, func(o *entity.Order) {
			o.Status, o.NeedsRefund = entity.OrderCancelled, true
			o.RefundAccount = &entity.RefundBankAccount{BankName: "BCA", AccountNumber: "1234567890"}
		}, "", "Pesanan dibatalkan · SA-1", []string{"BCA •••• 7890", "Lihat Pesanan"}},
		{entity.EmailCancelRefused, nil, "Sudah dikemas", "Permintaan batal tidak disetujui · SA-1", []string{"Sudah dikemas"}},
		{entity.EmailRefundDue, func(o *entity.Order) { o.NeedsRefund = true }, "", "Pembayaran Anda akan dikembalikan · SA-1", []string{"Isi Rekening Refund"}},
		{entity.EmailRefundDue, func(o *entity.Order) {
			o.NeedsRefund, o.RefundAccount = true, &entity.RefundBankAccount{BankName: "BCA", AccountNumber: "1234567890", RejectReason: "Nama beda"}
		}, "", "Kami butuh rekening lain untuk refund · SA-1", []string{"Nama beda", "Isi Rekening Refund"}},
		{entity.EmailRefundSent, nil, "138000", "Dana sudah dikembalikan · SA-1", []string{"Rp 138.000"}},
	} {
		t.Run(c.subject, func(t *testing.T) {
			f := setup()
			if c.change != nil {
				c.change(f.o)
			}
			e := f.send(t, entity.Email{Kind: c.kind, Locale: "id", Detail: c.detail})
			if e.Status != entity.EmailSent || e.SentAt == nil {
				t.Fatalf("saved %+v", e)
			}
			m := f.sender.sent[0]
			if m.Subject != c.subject || m.To != "budi@mail.id" || m.From != (mail.Address{Email: "no-reply@toko.id", Name: "Toko Budi"}) || m.ReplyTo != "cs@toko.id" {
				t.Fatalf("message = %+v", m)
			}
			for _, s := range append(c.has, "http://shop.test/orders/SA-1?token=tok") {
				if !strings.Contains(m.Text, s) {
					t.Errorf("text lacks %q:\n%s", s, m.Text)
				}
			}
			// Dark letters on the shop's yellow, and nothing typed becomes markup.
			if !strings.Contains(m.HTML, "color:#18181b;text-decoration:none") || strings.Contains(m.HTML, "<rusak>") || strings.Contains(m.HTML, "ZgotmplZ") {
				t.Errorf("html:\n%s", m.HTML)
			}
			f.send(t, entity.Email{Kind: c.kind, Locale: "en", Detail: c.detail})
			if en := f.sender.sent[1]; !strings.Contains(en.Text, "http://shop.test/en/orders/SA-1?token=tok") ||
				!strings.Contains(en.Text, "Hello Budi Santoso,") || en.Subject == m.Subject {
				t.Errorf("english = %s\n%s", en.Subject, en.Text)
			}
		})
	}
}

// One payment pays for two parcels: the email asks for it once, with everything in it.
func TestPlacedEmailOfTwoOrders(t *testing.T) {
	f := setup()
	other := order()
	other.OrderNo, other.Items[0].ProductName = "SA-2", "Topi"
	f.o.Siblings = []entity.OrderSibling{{OrderNo: "SA-2"}}
	f.uc.OrderRepo = fakeOrders{o: f.o, more: []*entity.Order{other}}
	f.send(t, entity.Email{Kind: entity.EmailOrderPlaced, Locale: "id"})
	m := f.sender.sent[0]
	for _, s := range []string{"SA-1, SA-2", "Kaos & Celana", "Topi", "Rp 250.000", "Rp 36.000", "-Rp 10.000", "Rp 276.000", "/orders/SA-1?token=tok"} {
		if !strings.Contains(m.Text, s) {
			t.Errorf("text lacks %q:\n%s", s, m.Text)
		}
	}
}

func TestStaleEmailsAreSkipped(t *testing.T) {
	for kind, status := range map[entity.EmailKind]entity.OrderStatus{
		entity.EmailOrderPlaced: entity.OrderPaid, entity.EmailOrderCancelled: entity.OrderPaid, entity.EmailRefundDue: entity.OrderCancelled,
	} {
		f := setup()
		f.o.Status = status
		if e := f.send(t, entity.Email{Kind: kind}); e.Status != entity.EmailSkipped || len(f.sender.sent) != 0 {
			t.Errorf("%s: %+v", kind, e)
		}
	}
}

func TestRetries(t *testing.T) {
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	clock.Set(func() time.Time { return now })
	t.Cleanup(func() { clock.Set(nil) })
	f := setup()
	f.sender.err = errors.New("timeout")
	e := entity.Email{Kind: entity.EmailOrderPlaced, Status: entity.EmailPending}
	for i, wait := range retryAfter {
		if e = f.send(t, e); e.Status != entity.EmailPending || !e.NextTryAt.Equal(now.Add(wait)) || e.Error != "timeout" {
			t.Fatalf("attempt %d: %+v", i+1, e)
		}
	}
	if e = f.send(t, e); e.Status != entity.EmailFailed {
		t.Fatalf("after the last attempt: %+v", e)
	}

	f.sender.err = fmt.Errorf("%w: no such address", mail.ErrRejected)
	if e = f.send(t, entity.Email{Kind: entity.EmailOrderPlaced}); e.Status != entity.EmailFailed {
		t.Fatalf("rejected: %+v", e)
	}
}

// A name reaches people who never asked for the email.
func TestNamesCarryNoLinks(t *testing.T) {
	for name, want := range map[string]string{"Siti O'Neil": "Halo Siti O'Neil,", "Menang di evil.com": "Halo,", "http://x": "Halo,", "": "Halo,"} {
		if got := lang("id").hello(name); got != want {
			t.Errorf("%q: %q", name, got)
		}
	}
}

func TestReadableOn(t *testing.T) {
	for bg, want := range map[string]string{"#4338ca": "#ffffff", "#fde047": "#18181b", "#000000": "#ffffff", "": "#ffffff"} {
		if got := readableOn(bg); got != want {
			t.Errorf("%s: %s", bg, got)
		}
	}
}
