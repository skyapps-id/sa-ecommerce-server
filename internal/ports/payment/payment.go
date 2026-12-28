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

type CheckoutRequest struct {
	// InvoiceNo is unique per attempt; providers refuse to reuse one.
	InvoiceNo string
	Amount    decimal.Decimal
	ExpiresAt time.Time
	Customer  Customer
	Items     []Item
	// ReturnURL is where the shopper lands after paying (or giving up).
	ReturnURL string
}

// Checkout is a started payment: send the shopper to RedirectURL.
type Checkout struct {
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
	CreateCheckout(ctx context.Context, req CheckoutRequest) (*Checkout, error)
	// ParseNotification verifies the callback (ErrInvalidSignature when it is
	// not authentic) and reads it. It must not trust anything unsigned.
	ParseNotification(ctx context.Context, n Notification) (*Event, error)
}
