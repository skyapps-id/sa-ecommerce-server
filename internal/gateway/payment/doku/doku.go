// Package doku takes payments through DOKU Checkout, a payment page DOKU
// hosts (RFC 0022 §2). Requests and callbacks are signed the same way.
package doku

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/httpjson"
	"sa-ecommerce/server/internal/ports/payment"
)

const (
	sandboxURL    = "https://api-sandbox.doku.com"
	productionURL = "https://api.doku.com"
	checkoutPath  = "/checkout/v1/payment"
	statusPath    = "/orders/v1/status/"

	maxInvoice  = 64
	maxItemName = 255
)

var (
	_ payment.Gateway       = (*Gateway)(nil)
	_ payment.StatusChecker = (*Gateway)(nil)
)

// methods are the channels that need nothing but what every order has;
// pay-later ones want more about the shopper.
var methods = []payment.Method{
	{Code: "QRIS", Kind: payment.KindQRIS, Name: "QRIS"},
	{Code: "VIRTUAL_ACCOUNT_BCA", Kind: payment.KindVA, Name: "BCA Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_BANK_MANDIRI", Kind: payment.KindVA, Name: "Mandiri Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_BRI", Kind: payment.KindVA, Name: "BRI Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_BNI", Kind: payment.KindVA, Name: "BNI Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_BANK_SYARIAH_MANDIRI", Kind: payment.KindVA, Name: "BSI Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_BANK_PERMATA", Kind: payment.KindVA, Name: "Permata Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_BANK_CIMB", Kind: payment.KindVA, Name: "CIMB Niaga Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_BANK_DANAMON", Kind: payment.KindVA, Name: "Danamon Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_BTN", Kind: payment.KindVA, Name: "BTN Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_BNC", Kind: payment.KindVA, Name: "BNC Virtual Account"},
	{Code: "VIRTUAL_ACCOUNT_DOKU", Kind: payment.KindVA, Name: "DOKU Virtual Account"},
	{Code: "EMONEY_OVO", Kind: payment.KindEwallet, Name: "OVO"},
	{Code: "EMONEY_DANA", Kind: payment.KindEwallet, Name: "DANA"},
	{Code: "EMONEY_SHOPEE_PAY", Kind: payment.KindEwallet, Name: "ShopeePay"},
	{Code: "EMONEY_LINKAJA", Kind: payment.KindEwallet, Name: "LinkAja"},
	{Code: "EMONEY_DOKU", Kind: payment.KindEwallet, Name: "DOKU Wallet"},
	{Code: "CREDIT_CARD", Kind: payment.KindCard, Name: "Kartu kredit/debit"},
	{Code: "ONLINE_TO_OFFLINE_ALFA", Kind: payment.KindStore, Name: "Alfamart"},
	{Code: "ONLINE_TO_OFFLINE_INDOMARET", Kind: payment.KindStore, Name: "Indomaret"},
}

type Config struct {
	ClientID   string
	SecretKey  string
	Production bool
	// NotifyURL is what the DOKU dashboard calls: its path is part of the signature.
	NotifyURL string
}

type Gateway struct {
	clientID, secret string
	notifyPath       string
	url              string
	http             *http.Client
}

func New(cfg Config) (*Gateway, error) {
	if cfg.ClientID == "" || cfg.SecretKey == "" {
		return nil, fmt.Errorf("doku needs a client id and a secret key")
	}
	n, err := url.Parse(cfg.NotifyURL)
	if err != nil || n.Path == "" {
		return nil, fmt.Errorf("doku: bad notification URL %q", cfg.NotifyURL)
	}
	g := &Gateway{clientID: cfg.ClientID, secret: cfg.SecretKey, notifyPath: n.Path, url: sandboxURL,
		http: httpjson.NewClient(15 * time.Second)}
	if cfg.Production {
		g.url = productionURL
	}
	return g, nil
}

func (*Gateway) Name() string { return "doku" }

// Methods are every channel the store can offer; the account must have them on.
func Methods() []payment.Method { return slices.Clone(methods) }

func (*Gateway) Options() payment.Options { return payment.Options{Methods: Methods()} }

type lineItem struct {
	Name     string `json:"name"`
	Price    int64  `json:"price"`
	Quantity int    `json:"quantity"`
}

type checkoutBody struct {
	Order struct {
		Amount            int64      `json:"amount"`
		InvoiceNumber     string     `json:"invoice_number"`
		Currency          string     `json:"currency"`
		CallbackURL       string     `json:"callback_url"`
		CallbackURLResult string     `json:"callback_url_result"`
		Language          string     `json:"language"`
		AutoRedirect      bool       `json:"auto_redirect"`
		LineItems         []lineItem `json:"line_items"`
	} `json:"order"`
	Payment struct {
		DueDate int      `json:"payment_due_date"`
		Methods []string `json:"payment_method_types,omitempty"`
	} `json:"payment"`
	Customer struct {
		Name  string `json:"name,omitempty"`
		Email string `json:"email,omitempty"`
		Phone string `json:"phone,omitempty"`
	} `json:"customer"`
}

func (g *Gateway) CreateCheckout(ctx context.Context, req payment.CheckoutRequest) (*payment.Checkout, error) {
	if !req.Amount.IsInteger() || !req.Amount.IsPositive() {
		return nil, fmt.Errorf("doku: amount %s is not whole rupiah", req.Amount)
	}
	if len(req.InvoiceNo) > maxInvoice {
		return nil, fmt.Errorf("doku: invoice number %q is longer than %d", req.InvoiceNo, maxInvoice)
	}
	// Rounded down: DOKU must stop taking money before the store gives up.
	minutes := int(req.ExpiresAt.Sub(clock.Now()) / time.Minute)
	if minutes < 1 {
		return nil, fmt.Errorf("doku: less than a minute left to pay")
	}
	var b checkoutBody
	b.Order.Amount, b.Order.InvoiceNumber, b.Order.Currency = req.Amount.IntPart(), req.InvoiceNo, "IDR"
	b.Order.CallbackURL, b.Order.CallbackURLResult = req.ReturnURL, req.ReturnURL
	b.Order.Language, b.Order.AutoRedirect = "ID", true
	if req.Locale == "en" {
		b.Order.Language = "EN"
	}
	b.Order.LineItems = lineItems(req)
	b.Payment.DueDate = minutes
	if req.Method != "" {
		b.Payment.Methods = []string{req.Method}
	}
	b.Customer.Name, b.Customer.Email, b.Customer.Phone = letters(req.Customer.Name), req.Customer.Email, phone(req.Customer.Phone)

	raw, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	var a struct {
		Response struct {
			Order struct {
				SessionID string `json:"session_id"`
			} `json:"order"`
			Payment struct {
				URL string `json:"url"`
			} `json:"payment"`
		} `json:"response"`
	}
	if err := g.call(ctx, http.MethodPost, checkoutPath, raw, &a); err != nil {
		return nil, err
	}
	u, err := url.Parse(a.Response.Payment.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("doku: no usable payment URL in the answer")
	}
	return &payment.Checkout{RedirectURL: a.Response.Payment.URL, ProviderRef: a.Response.Order.SessionID,
		ExpiresAt: req.ExpiresAt}, nil
}

// lineItems must add up to the amount and cannot be negative: an order with a
// discount goes as one line.
func lineItems(req payment.CheckoutRequest) []lineItem {
	one := []lineItem{{Name: "Pesanan " + req.InvoiceNo, Price: req.Amount.IntPart(), Quantity: 1}}
	sum := decimal.Zero
	out := make([]lineItem, 0, len(req.Items))
	for _, it := range req.Items {
		if it.Price.IsNegative() || !it.Price.IsInteger() {
			return one
		}
		sum = sum.Add(it.Price.Mul(decimal.NewFromInt(int64(it.Quantity))))
		out = append(out, lineItem{Name: itemName(it.Name), Price: it.Price.IntPart(), Quantity: it.Quantity})
	}
	if len(out) == 0 || !sum.Equal(req.Amount) {
		return one
	}
	return out
}

// itemName keeps the characters every channel takes.
func itemName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" .-/+,=_:'@%", r)) {
			return r
		}
		return ' '
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		s = "Produk"
	}
	return s[:min(len(s), maxItemName)]
}

func letters(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x80 && unicode.IsLetter(r) {
			return r
		}
		return ' '
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	return s[:min(len(s), maxItemName)]
}

// phone is 62812…, digits only; one that does not fit is left out.
func phone(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if strings.HasPrefix(s, "0") {
		s = "62" + s[1:]
	}
	if len(s) > 16 {
		return ""
	}
	return s
}

// statement is what DOKU says about a payment, in a callback or when asked.
type statement struct {
	Channel struct {
		ID string `json:"id"`
	} `json:"channel"`
	Transaction struct {
		Status string `json:"status"`
	} `json:"transaction"`
	Order struct {
		InvoiceNumber string          `json:"invoice_number"`
		Amount        decimal.Decimal `json:"amount"`
	} `json:"order"`
}

func (s statement) event() (*payment.Event, error) {
	if s.Order.InvoiceNumber == "" || s.Transaction.Status == "" {
		return nil, fmt.Errorf("doku: no invoice number or status")
	}
	ev := &payment.Event{InvoiceNo: s.Order.InvoiceNumber, Amount: s.Order.Amount, Method: s.Channel.ID,
		// FAILED is one try on a page that stays open: the shopper may go on
		// with another channel, so it ends nothing.
		Status: payment.StatusPending}
	switch s.Transaction.Status {
	case "SUCCESS":
		ev.Status = payment.StatusPaid
	case "EXPIRED":
		ev.Status = payment.StatusExpired
	}
	return ev, nil
}

func (g *Gateway) ParseNotification(_ context.Context, n payment.Notification) (*payment.Event, error) {
	h := n.Header
	if h.Get("Client-Id") != g.clientID {
		return nil, payment.ErrInvalidSignature
	}
	want := g.sign(h.Get("Request-Id"), h.Get("Request-Timestamp"), g.notifyPath, n.Body)
	if !hmac.Equal([]byte(h.Get("Signature")), []byte(want)) {
		return nil, payment.ErrInvalidSignature
	}
	// Its age is not checked: a retry comes up to 12 hours later, and a repeat
	// changes nothing.
	var s statement
	if err := json.Unmarshal(n.Body, &s); err != nil {
		return nil, fmt.Errorf("doku notification: %w", err)
	}
	return s.event()
}

func (g *Gateway) CheckStatus(ctx context.Context, invoiceNo string) (*payment.Event, error) {
	var s statement
	if err := g.call(ctx, http.MethodGet, statusPath+url.PathEscape(invoiceNo), nil, &s); err != nil {
		return nil, err
	}
	ev, err := s.event()
	if err == nil && ev.InvoiceNo != invoiceNo {
		return nil, fmt.Errorf("doku: asked about %s, got %s", invoiceNo, ev.InvoiceNo)
	}
	return ev, err
}

// Ping asks about a payment that cannot exist: "unknown" means the keys work.
func (g *Gateway) Ping(ctx context.Context) error {
	_, err := g.CheckStatus(ctx, "PING-"+uuid.NewString())
	if errors.Is(err, payment.ErrUnknownInvoice) {
		return nil
	}
	return err
}

// refused is a clear no from DOKU.
type refused struct {
	status int
	text   string
}

func (r *refused) Error() string       { return fmt.Sprintf("doku %d: %s", r.status, r.text) }
func (r *refused) KeysRefused() string { return r.text }

func (g *Gateway) call(ctx context.Context, method, path string, body []byte, dst any) error {
	id, at := uuid.NewString(), clock.Now().UTC().Format("2006-01-02T15:04:05Z")
	h := http.Header{}
	h.Set("Client-Id", g.clientID)
	h.Set("Request-Id", id)
	h.Set("Request-Timestamp", at)
	h.Set("Signature", g.sign(id, at, path, body))
	status, raw, err := httpjson.Do(ctx, g.http, method, g.url+path, h, body)
	if err != nil {
		return fmt.Errorf("doku: %w", err)
	}
	if status == http.StatusNotFound {
		return fmt.Errorf("doku: %w", payment.ErrUnknownInvoice)
	}
	if status >= 400 && status < 500 {
		return &refused{status: status, text: problem(raw)}
	}
	if status >= 300 {
		return fmt.Errorf("doku %d: %s", status, problem(raw))
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("doku: unreadable answer: %w", err)
	}
	return nil
}

// problem reads the reason of a refusal: {"message": [...]} from Checkout,
// {"error": {"message": ...}} or {"message": ...} from the rest.
func problem(raw []byte) string {
	var a struct {
		Message json.RawMessage `json:"message"`
		Error   json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(raw, &a)
	var in struct {
		Message json.RawMessage `json:"message"`
	}
	if json.Unmarshal(a.Error, &in) == nil && len(in.Message) > 0 {
		a.Error = in.Message
	}
	var parts []string
	for _, m := range []json.RawMessage{a.Message, a.Error} {
		var one string
		var many []string
		switch {
		case len(m) == 0:
		case json.Unmarshal(m, &one) == nil:
			parts = append(parts, one)
		case json.Unmarshal(m, &many) == nil:
			parts = append(parts, many...)
		default:
			parts = append(parts, string(m))
		}
	}
	s := strings.Join(parts, ", ")
	if s == "" {
		s = "no reason given"
	}
	return s[:min(len(s), 300)]
}

// sign is DOKU's non-SNAP signature; a request without a body has no digest.
func (g *Gateway) sign(requestID, timestamp, target string, body []byte) string {
	parts := "Client-Id:" + g.clientID + "\nRequest-Id:" + requestID + "\nRequest-Timestamp:" + timestamp +
		"\nRequest-Target:" + target
	if len(body) > 0 {
		d := sha256.Sum256(body)
		parts += "\nDigest:" + base64.StdEncoding.EncodeToString(d[:])
	}
	m := hmac.New(sha256.New, []byte(g.secret))
	m.Write([]byte(parts))
	return "HMACSHA256=" + base64.StdEncoding.EncodeToString(m.Sum(nil))
}
