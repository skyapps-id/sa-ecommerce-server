// Package payment is the port for payment gateways. Each brand (DOKU,
// Midtrans, Xendit, ...) is one adapter; the built-in sandbox has its own
// payment page for testing. Every adapter turns its callbacks into the same
// Event, so the order logic never knows which brand is behind it.
package payment

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/shopspring/decimal"
)

// ErrInvalidSignature: the callback did not come from the provider.
var ErrInvalidSignature = errors.New("payment: invalid notification signature")

type Customer struct {
	Name  string
	Email string
	Phone string
}

type Item struct {
	Name     string
	Price    decimal.Decimal
	Quantity int
}

// Method kinds. VA and QRIS are paid with a code, shown by the store when the
// gateway hands it over; everything else is paid on the gateway's own page.
const (
	KindVA      = "va"
	KindQRIS    = "qris"
	KindEwallet = "ewallet"
	KindCard    = "card"
	// KindStore is paid in cash at a convenience store.
	KindStore = "store"
	// KindTransfer goes to the store's own bank account, no gateway between.
	KindTransfer = "transfer"
	// KindOnline is a gateway whose own page asks how to pay.
	KindOnline = "online"
)

// MethodOnline stands for a KindOnline gateway beside other methods.
const MethodOnline = "ONLINE"

// Method is one way to pay that the shopper picks in the store.
type Method struct {
	// Code is the provider's name for it, the same as Event.Method.
	Code string
	Kind string
	Name string
	// MinAmount is the smallest bill it takes; zero for no limit.
	MinAmount decimal.Decimal
}

// Options is what the store may offer before a payment starts.
type Options struct {
	// Methods is empty when the shopper picks one on the gateway's own page.
	Methods []Method
	// SimulatorURL is where a test code is paid (?code= opens its bill); empty
	// in production.
	SimulatorURL string
}

// Find returns the method with this code.
func (o Options) Find(code string) (Method, bool) {
	for _, m := range o.Methods {
		if m.Code == code {
			return m, true
		}
	}
	return Method{}, false
}

type CheckoutRequest struct {
	// Method is one of Options.Methods; empty when the gateway's page asks.
	Method string
	// InvoiceNo is unique per attempt; providers refuse to reuse one.
	InvoiceNo string
	Amount    decimal.Decimal
	ExpiresAt time.Time
	Customer  Customer
	Items     []Item
	// ReturnURL is where the shopper lands after paying (or giving up).
	ReturnURL string
	// Locale is the shopper's language: "id" or "en".
	Locale string
}

// Checkout is a started payment: show Code in the store, or send the shopper
// to RedirectURL.
type Checkout struct {
	// CodeKind is KindVA (Code is the account number) or KindQRIS (Code is the
	// text of the QR); both are empty when RedirectURL is used.
	CodeKind    string
	Code        string
	RedirectURL string
	ProviderRef string
	ExpiresAt   time.Time
}

// Event statuses, the same for every provider.
const (
	StatusPending = "pending"
	StatusPaid    = "paid"
	StatusFailed  = "failed"
	StatusExpired = "expired"
)

// Event is a verified callback in the shape every adapter shares.
type Event struct {
	InvoiceNo   string
	ProviderRef string
	Status      string
	Amount      decimal.Decimal
	// Method is the provider's name for how it was paid, e.g. "VIRTUAL_ACCOUNT_BCA".
	Method string
}

// Notification is a callback exactly as it arrived.
type Notification struct {
	Header http.Header
	// Path is the request path, which some providers sign.
	Path string
	Body []byte
}

type Gateway interface {
	// Name is the adapter's id, e.g. "sandbox" or "doku"; it is stored with each payment.
	Name() string
	Options() Options
	CreateCheckout(ctx context.Context, req CheckoutRequest) (*Checkout, error)
	// ParseNotification verifies the callback (ErrInvalidSignature when it is
	// not authentic) and reads it. It must not trust anything unsigned.
	ParseNotification(ctx context.Context, n Notification) (*Event, error)
}

// ErrUnknownInvoice: the gateway has no payment under this number (yet).
var ErrUnknownInvoice = errors.New("payment: unknown invoice")

// StatusChecker is a gateway that can be asked how an attempt stands. The
// worker asks for the callbacks that got lost (RFC 0022 §2).
type StatusChecker interface {
	CheckStatus(ctx context.Context, invoiceNo string) (*Event, error)
}
