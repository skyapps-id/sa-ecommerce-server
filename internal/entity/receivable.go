package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// What customers of a store owe and pay later (RFC 0029).

const (
	RefReceivablePayment = "receivable_payment"

	DocReceivablePayment DocType = "RECEIVABLE_PAYMENT"
)

// Receivable is what one customer owes the branches one may see.
type Receivable struct {
	CustomerID string
	Customer   string
	Phone      string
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

// CustomerDebt is a customer with the sales they still owe, first due first.
type CustomerDebt struct {
	Customer CustomerBalance
	Sales    []OpenSale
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
	CustomerID    string
	Customer      string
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
	ClientID   string
	CustomerID string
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
	Statuses   []PaymentStatus
	CustomerID string
	Search     string
	Page       int
	Limit      int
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
