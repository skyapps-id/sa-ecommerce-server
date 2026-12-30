package doku

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/ports/payment"
)

func gateway(t *testing.T, h http.HandlerFunc) *Gateway {
	t.Helper()
	g, err := New(Config{ClientID: "MCH-1", SecretKey: "SK-1",
		NotifyURL: "https://api.shop.test/v1/webhooks/payments/doku"})
	if err != nil {
		t.Fatal(err)
	}
	if h != nil {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		g.url = srv.URL
	}
	return g
}

// The expected values were computed with openssl, not with this code.
func TestSign(t *testing.T) {
	g := gateway(t, nil)
	for _, c := range []struct{ body, want string }{
		{`{"a":1}`, "HMACSHA256=TyAn+cLZ1H1MBWXlPq5SvsikXXq1SvjnsVLbzLi78r4="},
		{"", "HMACSHA256=95EW2Lf5csUtOoo2A3yIOB+iIdyZvzX8dQDHHMggX6o="},
	} {
		if got := g.sign("req-1", "2026-12-30T01:02:03Z", "/checkout/v1/payment", []byte(c.body)); got != c.want {
			t.Errorf("sign(%q) = %s, want %s", c.body, got, c.want)
		}
	}
}

func request() payment.CheckoutRequest {
	return payment.CheckoutRequest{Method: "QRIS", InvoiceNo: "SA-1-P1", Amount: decimal.NewFromInt(118000),
		ExpiresAt: time.Now().Add(90*time.Minute + 30*time.Second), ReturnURL: "https://shop.test/orders/SA-1", Locale: "en",
		Customer: payment.Customer{Name: "Siti 2 Nur'aini", Email: "s@mail.test", Phone: "0812-3456-7890"},
		Items: []payment.Item{{Name: "Kaos (Merah | M) 👕", Price: decimal.NewFromInt(50000), Quantity: 2},
			{Name: "Ongkos kirim", Price: decimal.NewFromInt(18000), Quantity: 1}}}
}

func TestCheckout(t *testing.T) {
	var got checkoutBody
	var g *Gateway
	g = gateway(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		h := r.Header
		if r.Method != http.MethodPost || r.URL.Path != checkoutPath ||
			h.Get("Signature") != g.sign(h.Get("Request-Id"), h.Get("Request-Timestamp"), checkoutPath, raw) {
			t.Errorf("bad request: %s %s %v", r.Method, r.URL.Path, h)
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(w, `{"message":["SUCCESS"],"response":{"order":{"session_id":"S1"},"payment":{"url":"https://sandbox.doku.com/checkout/x"}}}`)
	})
	co, err := g.CreateCheckout(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	if co.RedirectURL != "https://sandbox.doku.com/checkout/x" || co.ProviderRef != "S1" || co.Code != "" {
		t.Fatalf("checkout = %+v", co)
	}
	if got.Order.Amount != 118000 || got.Payment.DueDate != 90 || got.Order.Language != "EN" ||
		len(got.Order.LineItems) != 2 || got.Order.LineItems[0].Name != "Kaos Merah M" ||
		got.Customer.Name != "Siti Nur aini" || got.Customer.Phone != "6281234567890" ||
		len(got.Payment.Methods) != 1 || got.Payment.Methods[0] != "QRIS" {
		t.Fatalf("sent %+v", got)
	}
}

func TestDiscountGoesAsOneLine(t *testing.T) {
	req := request()
	req.Items = append(req.Items, payment.Item{Name: "Potongan", Price: decimal.NewFromInt(-8000), Quantity: 1})
	req.Amount = decimal.NewFromInt(110000)
	if l := lineItems(req); len(l) != 1 || l[0].Price != 110000 || l[0].Quantity != 1 {
		t.Fatalf("lines = %+v", l)
	}
}

func TestCheckoutRefused(t *testing.T) {
	g := gateway(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":["PAYMENT CHANNEL IS INACTIVE"]}`)
	})
	if _, err := g.CreateCheckout(context.Background(), request()); err == nil || !strings.Contains(err.Error(), "INACTIVE") {
		t.Fatalf("err = %v", err)
	}
}

func callback(g *Gateway, status string, at time.Time) payment.Notification {
	body := []byte(`{"channel":{"id":"VIRTUAL_ACCOUNT_BCA"},"transaction":{"status":"` + status + `"},"order":{"invoice_number":"SA-1-P1","amount":118000}}`)
	n := payment.Notification{Header: http.Header{}, Path: g.notifyPath, Body: body}
	ts := at.UTC().Format("2006-01-02T15:04:05Z")
	n.Header.Set("Client-Id", g.clientID)
	n.Header.Set("Request-Id", "r1")
	n.Header.Set("Request-Timestamp", ts)
	n.Header.Set("Signature", g.sign("r1", ts, g.notifyPath, body))
	return n
}

func TestNotification(t *testing.T) {
	g, ctx := gateway(t, nil), context.Background()
	for status, want := range map[string]string{"SUCCESS": payment.StatusPaid, "FAILED": payment.StatusPending,
		"EXPIRED": payment.StatusExpired, "REFUNDED": payment.StatusPending} {
		ev, err := g.ParseNotification(ctx, callback(g, status, time.Now()))
		if err != nil || ev.Status != want || ev.InvoiceNo != "SA-1-P1" || ev.Method != "VIRTUAL_ACCOUNT_BCA" ||
			!ev.Amount.Equal(decimal.NewFromInt(118000)) {
			t.Errorf("%s: %+v, %v", status, ev, err)
		}
	}
	changed := callback(g, "FAILED", time.Now())
	changed.Body = []byte(strings.Replace(string(changed.Body), "FAILED", "SUCCESS", 1))
	other := callback(g, "SUCCESS", time.Now())
	other.Header.Set("Client-Id", "MCH-2")
	for name, n := range map[string]payment.Notification{"changed body": changed, "another client": other,
		"no headers": {Header: http.Header{}, Body: other.Body}} {
		if _, err := g.ParseNotification(ctx, n); !errors.Is(err, payment.ErrInvalidSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckStatus(t *testing.T) {
	g := gateway(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == statusPath+"missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"channel":{"id":"QRIS"},"transaction":{"status":"SUCCESS"},"order":{"invoice_number":"SA-1-P1","amount":118000}}`)
	})
	ctx := context.Background()
	if ev, err := g.CheckStatus(ctx, "SA-1-P1"); err != nil || ev.Status != payment.StatusPaid {
		t.Fatalf("%+v, %v", ev, err)
	}
	if _, err := g.CheckStatus(ctx, "SA-2-P1"); err == nil {
		t.Fatal("took an answer about another invoice")
	}
	if _, err := g.CheckStatus(ctx, "missing"); !errors.Is(err, payment.ErrUnknownInvoice) {
		t.Fatalf("missing: %v", err)
	}
}

func TestPing(t *testing.T) {
	status := http.StatusNotFound
	g := gateway(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"message":"Invalid Client ID"}}`)
	})
	ctx := context.Background()
	if err := g.Ping(ctx); err != nil {
		t.Fatalf("an unknown invoice means the keys work: %v", err)
	}
	var no interface{ KeysRefused() string }
	status = http.StatusUnauthorized
	if err := g.Ping(ctx); !errors.As(err, &no) || no.KeysRefused() != "Invalid Client ID" {
		t.Fatalf("wrong keys: %v", err)
	}
	status = http.StatusBadGateway
	no = nil
	if err := g.Ping(ctx); err == nil || errors.As(err, &no) {
		t.Fatalf("an outage is not a refusal: %v", err)
	}
}

func TestProblem(t *testing.T) {
	for raw, want := range map[string]string{
		`{"message":["A","B"]}`:                    "A, B",
		`{"error":{"code":"x","message":"Wrong"}}`: "Wrong",
		`{"error":{"code":"x"}}`:                   `{"code":"x"}`,
		`<html>`:                                   "no reason given",
	} {
		if got := problem([]byte(raw)); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}
