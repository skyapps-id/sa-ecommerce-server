package sandbox

import (
	"context"
	"errors"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/ports/payment"
)

func TestNotificationRoundTrip(t *testing.T) {
	g := New("secret", "http://api.test/")
	co, err := g.CreateCheckout(context.Background(), payment.CheckoutRequest{InvoiceNo: "SA-1-P1"})
	if err != nil {
		t.Fatal(err)
	}
	if co.RedirectURL != "http://api.test/v1/sandbox/payments/SA-1-P1" || !strings.HasPrefix(co.ProviderRef, "SBX-") {
		t.Fatalf("checkout = %+v", co)
	}

	n, err := g.Notify(Body{InvoiceNo: "SA-1-P1", ProviderRef: co.ProviderRef, Status: "paid", Amount: "150000", Method: "QRIS"})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := g.ParseNotification(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Status != payment.StatusPaid || ev.Amount.IntPart() != 150000 || ev.InvoiceNo != "SA-1-P1" {
		t.Fatalf("event = %+v", ev)
	}

	// A changed body or another secret fails the check.
	n.Body = []byte(strings.Replace(string(n.Body), "150000", "1", 1))
	if _, err := g.ParseNotification(context.Background(), n); !errors.Is(err, payment.ErrInvalidSignature) {
		t.Fatalf("tampered body: %v", err)
	}
	other, _ := New("other", "http://api.test").Notify(Body{InvoiceNo: "x", Status: "paid", Amount: "1"})
	if _, err := g.ParseNotification(context.Background(), other); !errors.Is(err, payment.ErrInvalidSignature) {
		t.Fatalf("foreign secret: %v", err)
	}
}
