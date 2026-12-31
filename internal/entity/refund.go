package entity

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Refund accounts (RFC 0019): where a shopper's money goes back to.

// MaxBankAccounts is how many bank accounts a customer may save.
const MaxBankAccounts = 5

type Bank struct {
	// Code is the bank's clearing code.
	Code string
	Name string
}

// Banks a refund can be sent to.
var Banks = []Bank{
	{"014", "BCA"}, {"008", "Bank Mandiri"}, {"009", "BNI"}, {"002", "BRI"}, {"451", "Bank Syariah Indonesia (BSI)"},
	{"200", "BTN"}, {"022", "CIMB Niaga"}, {"013", "Permata Bank"}, {"011", "Bank Danamon"}, {"028", "OCBC Indonesia"},
	{"016", "Maybank Indonesia"}, {"019", "Panin Bank"}, {"023", "UOB Indonesia"}, {"213", "SMBC Indonesia (Jenius)"},
	{"426", "Bank Mega"}, {"153", "Bank Sinarmas"}, {"147", "Bank Muamalat"}, {"110", "Bank BJB"},
	{"111", "Bank Jakarta"}, {"113", "Bank Jateng"}, {"114", "Bank Jatim"}, {"501", "blu by BCA Digital"},
	{"535", "SeaBank"}, {"542", "Bank Jago"}, {"490", "Bank Neo Commerce"}, {"567", "Allo Bank"},
}

func FindBank(code string) (Bank, bool) {
	for _, b := range Banks {
		if b.Code == code {
			return b, true
		}
	}
	return Bank{}, false
}

// BankAccount is one a customer saved.
type BankAccount struct {
	ID            string
	CustomerID    string
	BankCode      string
	BankName      string
	AccountNumber string
	AccountHolder string
	IsDefault     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// RefundBankAccount is where one order's refund goes, copied so that later changes
// to the saved account do not reach it.
type RefundBankAccount struct {
	OrderID       string
	BankCode      string
	BankName      string
	AccountNumber string
	AccountHolder string
	// RejectReason: the store could not send money there and asks for another.
	RejectReason string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// MaskAccount shows only the last four digits, for order pages, which anyone
// with the order's link can open.
func MaskAccount(number string) string {
	if len(number) <= 4 {
		return number
	}
	return strings.Repeat("•", 4) + " " + number[len(number)-4:]
}

type RefundStatus string

const (
	// RefundWaitingAccount: nobody said yet where the money goes, or the store
	// refused that account.
	RefundWaitingAccount RefundStatus = "waiting_account"
	// RefundReady: the store has to send it.
	RefundReady RefundStatus = "ready"
	RefundDone  RefundStatus = "done"
)

func (s RefundStatus) Valid() bool {
	return s == RefundWaitingAccount || s == RefundReady || s == RefundDone
}

// RefundState is empty for an order without a refund. Money must be loaded to
// tell a finished refund.
func (o *Order) RefundState() RefundStatus {
	switch {
	case o.NeedsRefund && (o.RefundAccount == nil || o.RefundAccount.RejectReason != ""):
		return RefundWaitingAccount
	case o.NeedsRefund:
		return RefundReady
	case o.Money != nil && len(o.Money.Refunds) > 0:
		return RefundDone
	}
	return ""
}

// RefundRow is one order waiting for a refund, or one refund that was made.
type RefundRow struct {
	OrderNo     string
	OrderStatus OrderStatus
	CustomerID  *string
	ContactName string
	Phone       string
	Status      RefundStatus
	Amount      decimal.Decimal
	// At is when the refund came up, or when it was made.
	At            time.Time
	Reason        string
	BankName      string
	AccountNumber string
	AccountHolder string
	RejectReason  string
	Via           string
	CashAccount   string
	Note          string
	Branch        string
}

type RefundFilter struct {
	Statuses []RefundStatus
	// Query matches the order number, the shopper or the account.
	Query string
	Page  int
	Limit int
}
