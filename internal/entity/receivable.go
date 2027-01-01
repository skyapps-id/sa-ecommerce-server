package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// What buyers in a store owe and pay later (RFC 0029).

const (
	RefReceivablePayment = "receivable_payment"

	DocReceivablePayment DocType = "RECEIVABLE_PAYMENT"
)

// StoreBuyer is someone who buys in a store, known by name so they can buy on
// credit. They need no account in the online store.
type StoreBuyer struct {
	ID      string
	Name    string
	Phone   string
	Address string
	Notes   string
	// CreditLimit is the most they may owe at once; nil is no limit.
	CreditLimit *decimal.Decimal
	IsActive    bool
	// Owed is their debt to every branch.
	Owed      decimal.Decimal
	CreatedAt time.Time
}

type StoreBuyerInput struct {
	Name        string
	Phone       string
	Address     string
	Notes       string
	CreditLimit *decimal.Decimal
	IsActive    bool
}

type StoreBuyerFilter struct {
	Search string
	// Active keeps those who can still buy.
	Active bool
	Page   int
	Limit  int
}

type StoreBuyerList struct {
	Items   []StoreBuyer
	HasMore bool
}

// Receivable is what one buyer owes the branches one may see.
type Receivable struct {
	BuyerID string
	Buyer   string
	Phone   string
	// Branch names the branches they owe, joined.
	Branch  string
	Debt    decimal.Decimal
	Overdue decimal.Decimal
	// DueSoon falls due within 7 days.
	DueSoon decimal.Decimal
	Sales   int
	NextDue time.Time
}

type ReceivableTotals struct {
	Debt, Overdue, DueSoon decimal.Decimal
}

// OpenSale is a sale not fully paid yet.
type OpenSale struct {
	ID           string
	Number       string
	BranchID     string
	Branch       string
	BusinessDate time.Time
	DueDate      time.Time
	TotalAmount  decimal.Decimal
	OwedAmount   decimal.Decimal
}

// BuyerDebt is a buyer with the sales they still owe, first due first.
type BuyerDebt struct {
	Buyer StoreBuyer
	Sales []OpenSale
}

type ReceivableAllocation struct {
	StoreSaleID string
	Number      string
	Amount      decimal.Decimal
}

type ReceivablePayment struct {
	ID            string
	ClientID      string
	Number        string
	BuyerID       string
	Buyer         string
	BranchID      string
	Branch        string
	BusinessDate  time.Time
	Method        StorePayment
	CashAccountID string
	CashAccount   string
	Amount        decimal.Decimal
	Reference     string
	Notes         string
	Status        PaymentStatus
	CreatedBy     *string
	CreatedName   string
	CreatedAt     time.Time
	VoidReason    string
	Allocations   []ReceivableAllocation `gorm:"-"`
}

type ReceivablePaymentInput struct {
	// ClientID makes a repeated request give one payment.
	ClientID string
	BuyerID  string
	// BranchID is whose sales it pays.
	BranchID      string
	BusinessDate  *time.Time
	Method        StorePayment
	CashAccountID string
	Amount        decimal.Decimal
	Reference     string
	Notes         string
	// Allocations say which sales; empty pays what is due first.
	Allocations []ReceivableAllocation
}

type ReceivablePaymentFilter struct {
	Statuses []PaymentStatus
	BuyerID  string
	Search   string
	Page     int
	Limit    int
}

type ReceivablePaymentList struct {
	Items   []ReceivablePayment
	HasMore bool
}

// SalePayment is what one payment put towards a sale.
type SalePayment struct {
	ID           string
	Number       string
	BusinessDate time.Time
	Method       StorePayment
	CashAccount  string
	Amount       decimal.Decimal
}
