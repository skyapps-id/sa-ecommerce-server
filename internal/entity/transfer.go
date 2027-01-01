package entity

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Bank transfers (RFC 0030): the shopper sends the money to the store's own
// account and staff confirm it against the bank statement.

// PaymentTransfer is the provider of payments sent to the store's own account.
const PaymentTransfer = "transfer"

// transferPrefix starts the method code of an account; its id follows.
const transferPrefix = "TRANSFER_"

// The unique code always has three digits, whatever the total.
const (
	TransferCodeMin = 100
	TransferCodeMax = 999
)

// MinTransfer is the smallest bill paid by transfer: most banks send no less.
var MinTransfer = decimal.NewFromInt(10000)

// Transfer statuses.
const (
	// TransferWaiting: no proof yet.
	TransferWaiting = "waiting"
	// TransferSubmitted: the shopper says it was sent; staff must look.
	TransferSubmitted = "submitted"
	// TransferRejected: the money was not found; the shopper may send another proof.
	TransferRejected = "rejected"
	TransferReceived = "received"
)

// BankTransfer is what a payment by transfer has besides the payment itself.
type BankTransfer struct {
	// OrderID is the order whose total carries the unique code.
	OrderID       string
	CashAccountID string
	BankName      string
	AccountNumber string
	AccountHolder string
	UniqueCode    int
	// Amount is what the shopper was asked to send.
	Amount decimal.Decimal
	Status string
	// SenderName is whose account it came from, if the shopper said so.
	SenderName   string
	SubmittedAt  *time.Time
	RejectReason string
	// ReceivedAmount is what arrived.
	ReceivedAmount *decimal.Decimal
	DecidedBy      *string
	DecidedAt      *time.Time
}

// UnderReview: the shopper sent proof and the store has not answered. Such an
// order neither expires nor changes its payment.
func (p *Payment) UnderReview() bool {
	return p != nil && p.Transfer != nil && p.Status == PaymentPending && p.Transfer.Status == TransferSubmitted
}

// Surplus is what a transfer brought more than the bill, over and above the code.
func (p *Payment) Surplus() decimal.Decimal {
	if p.Transfer == nil || p.Transfer.ReceivedAmount == nil {
		return decimal.Zero
	}
	return decimal.Max(p.Transfer.ReceivedAmount.Sub(p.Amount), decimal.Zero)
}

// TransferReceivable: staff may record that the order's transfer arrived, even
// after it expired or was cancelled: the money is then used or refunded.
func (o *Order) TransferReceivable() bool {
	p := o.Payment
	if p == nil || p.Transfer == nil || p.Transfer.Status == TransferReceived || p.Status == PaymentPaid {
		return false
	}
	return o.Status == OrderPendingPayment || o.Status == OrderExpired || o.Status == OrderCancelled
}

// TransferCode picks the unique code for a bill: what is sent is the bill less
// the code, never ends in 00 (that looks like a rounded amount) and is not one
// of taken. from says where to start looking, so codes do not run in a row.
func TransferCode(bill decimal.Decimal, taken map[string]bool, from int) (code int, ok bool) {
	n := TransferCodeMax - TransferCodeMin + 1
	hundred := decimal.NewFromInt(100)
	for i := range n {
		code = TransferCodeMin + (from+i)%n
		amount := bill.Sub(decimal.NewFromInt(int64(code)))
		if !amount.Mod(hundred).IsZero() && !taken[amount.StringFixed(0)] {
			return code, true
		}
	}
	return 0, false
}

// TransferSettings say whether transfers are offered and to which accounts.
type TransferSettings struct {
	Enabled    bool     `json:"enabled"`
	AccountIDs []string `json:"account_ids"`
}

// TakesTransfers: shoppers can be told to send money to the account.
func (a *CashAccount) TakesTransfers() bool {
	return a.Type == CashTypeBank && a.IsActive && a.BankName != "" && a.AccountNumber != "" && a.AccountHolder != ""
}

// TransferMethod is the payment method of an account.
func TransferMethod(accountID string) string { return transferPrefix + accountID }

// TransferAccountID is the account of a method; ok is false for another kind of method.
func TransferAccountID(method string) (id string, ok bool) {
	return strings.CutPrefix(method, transferPrefix)
}

// TransferLabel names the payment channel of an account in the books.
func TransferLabel(t *BankTransfer) string {
	no := t.AccountNumber
	if len(no) > 4 {
		no = no[len(no)-4:]
	}
	return "Transfer " + t.BankName + " " + no
}
