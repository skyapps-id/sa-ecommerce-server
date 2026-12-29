// Package sandbox is a payment gateway for development and tests. A virtual
// account or QRIS gets a code that the store shows and that is paid in the
// simulator on this server (/v1/sandbox/payments), like a banking app; an
// e-wallet or card is paid on a page of its own (/v1/sandbox/payments/:invoice).
// Both answer with a signed callback through the same webhook path as a real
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
	"math/big"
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
	// pageURL is the simulator; a payment page's invoice number is appended.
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
	return &Gateway{secret: key, pageURL: strings.TrimRight(apiBaseURL, "/") + "/v1/sandbox/payments"}
}

func (*Gateway) Name() string { return "sandbox" }

// vaPrefix starts a bank's sandbox account numbers. No real bank uses them.
var vaPrefix = map[string]string{
	"SANDBOX_VA_BCA": "9901", "SANDBOX_VA_MANDIRI": "9902", "SANDBOX_VA_BNI": "9903", "SANDBOX_VA_BRI": "9904",
}

func (g *Gateway) Options() payment.Options {
	return payment.Options{SimulatorURL: g.pageURL, Methods: []payment.Method{
		{Code: "SANDBOX_QRIS", Kind: payment.KindQRIS, Name: "QRIS"},
		{Code: "SANDBOX_VA_BCA", Kind: payment.KindVA, Name: "BCA Virtual Account"},
		{Code: "SANDBOX_VA_MANDIRI", Kind: payment.KindVA, Name: "Mandiri Virtual Account"},
		{Code: "SANDBOX_VA_BNI", Kind: payment.KindVA, Name: "BNI Virtual Account"},
		{Code: "SANDBOX_VA_BRI", Kind: payment.KindVA, Name: "BRI Virtual Account"},
		{Code: "SANDBOX_EWALLET", Kind: payment.KindEwallet, Name: "E-wallet"},
		{Code: "SANDBOX_CARD", Kind: payment.KindCard, Name: "Kartu kredit/debit"},
	}}
}

// random is n characters from alphabet.
func random(alphabet string, n int) (string, error) {
	out := make([]byte, n)
	for i := range out {
		k, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		out[i] = alphabet[k.Int64()]
	}
	return string(out), nil
}

func (g *Gateway) CreateCheckout(_ context.Context, req payment.CheckoutRequest) (*payment.Checkout, error) {
	ref := make([]byte, 8)
	if _, err := rand.Read(ref); err != nil {
		return nil, err
	}
	co := &payment.Checkout{ProviderRef: "SBX-" + strings.ToUpper(hex.EncodeToString(ref)), ExpiresAt: req.ExpiresAt}
	prefix, isVA := vaPrefix[req.Method]
	switch {
	case isVA:
		digits, err := random("0123456789", 12)
		if err != nil {
			return nil, err
		}
		co.CodeKind, co.Code = payment.KindVA, prefix+digits
	case req.Method == "SANDBOX_QRIS":
		// Not a real QRIS text, so no banking app can take it for one.
		text, err := random("ABCDEFGHJKMNPQRSTUVWXYZ23456789", 10)
		if err != nil {
			return nil, err
		}
		co.CodeKind, co.Code = payment.KindQRIS, "SANDBOX-QRIS-"+text
	default:
		g.returns.Store(req.InvoiceNo, req.ReturnURL)
		co.RedirectURL = g.pageURL + "/" + url.PathEscape(req.InvoiceNo)
	}
	return co, nil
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
