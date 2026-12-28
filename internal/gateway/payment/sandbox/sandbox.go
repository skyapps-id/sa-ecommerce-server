// Package sandbox is a payment gateway for development and tests. Its
// payment page lives on this server (/v1/sandbox/payments/:invoice) and
// answers with a signed callback through the same webhook path as a real
// provider, so the whole flow can be tried without one.
package sandbox

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/ports/payment"
)

// SignatureHeader carries hex(HMAC-SHA256(secret, body)).
const SignatureHeader = "X-Sandbox-Signature"

var _ payment.Gateway = (*Gateway)(nil)

type Gateway struct {
	secret []byte
	// pageURL is the payment page's base URL; the invoice number is appended.
	pageURL string
	// returns remembers where each attempt goes back to; lost on restart,
	// when the page falls back to the store's order page.
	returns sync.Map
}

// New signs callbacks with secret; an empty secret gets a random one, which
// is enough because the sandbox page and the webhook run in the same process.
func New(secret, apiBaseURL string) *Gateway {
	key := []byte(secret)
	if len(key) == 0 {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
	}
	return &Gateway{secret: key, pageURL: strings.TrimRight(apiBaseURL, "/") + "/v1/sandbox/payments/"}
}

func (*Gateway) Name() string { return "sandbox" }

func (g *Gateway) CreateCheckout(_ context.Context, req payment.CheckoutRequest) (*payment.Checkout, error) {
	ref := make([]byte, 8)
	if _, err := rand.Read(ref); err != nil {
		return nil, err
	}
	g.returns.Store(req.InvoiceNo, req.ReturnURL)
	return &payment.Checkout{
		RedirectURL: g.pageURL + url.PathEscape(req.InvoiceNo),
		ProviderRef: "SBX-" + strings.ToUpper(hex.EncodeToString(ref)),
		ExpiresAt:   req.ExpiresAt,
	}, nil
}

// ReturnURL is where the shopper goes after the sandbox page, if known.
func (g *Gateway) ReturnURL(invoiceNo string) (string, bool) {
	v, ok := g.returns.Load(invoiceNo)
	if !ok {
		return "", false
	}
	return v.(string), true
}

// Body is the sandbox callback payload.
type Body struct {
	InvoiceNo   string `json:"invoice_no"`
	ProviderRef string `json:"provider_ref"`
	Status      string `json:"status"`
	Amount      string `json:"amount"`
	Method      string `json:"method"`
}

// Notify builds a signed callback, as the sandbox page sends it.
func (g *Gateway) Notify(b Body) (payment.Notification, error) {
	raw, err := json.Marshal(b)
	if err != nil {
		return payment.Notification{}, err
	}
	n := payment.Notification{Header: map[string][]string{}, Path: "/v1/webhooks/payments/sandbox", Body: raw}
	n.Header.Set(SignatureHeader, g.sign(raw))
	return n, nil
}

func (g *Gateway) ParseNotification(_ context.Context, n payment.Notification) (*payment.Event, error) {
	got, err := hex.DecodeString(n.Header.Get(SignatureHeader))
	want, _ := hex.DecodeString(g.sign(n.Body))
	if err != nil || !hmac.Equal(got, want) {
		return nil, payment.ErrInvalidSignature
	}
	var b Body
	if err := json.Unmarshal(n.Body, &b); err != nil {
		return nil, fmt.Errorf("sandbox notification: %w", err)
	}
	amount, err := decimal.NewFromString(b.Amount)
	if err != nil {
		return nil, fmt.Errorf("sandbox notification amount: %w", err)
	}
	switch b.Status {
	case payment.StatusPaid, payment.StatusFailed, payment.StatusExpired, payment.StatusPending:
	default:
		return nil, fmt.Errorf("sandbox notification status %q", b.Status)
	}
	return &payment.Event{InvoiceNo: b.InvoiceNo, ProviderRef: b.ProviderRef, Status: b.Status,
		Amount: amount, Method: b.Method}, nil
}

func (g *Gateway) sign(body []byte) string {
	m := hmac.New(sha256.New, g.secret)
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}
