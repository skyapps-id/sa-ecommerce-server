package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Cash & bank accounts (RFC 0012 §1–2): the minimal part purchasing needs.

type CashAccountType string

const (
	CashTypeCash    CashAccountType = "cash"
	CashTypeBank    CashAccountType = "bank"
	CashTypeEwallet CashAccountType = "ewallet"
)

func (t CashAccountType) Valid() bool {
	return t == CashTypeCash || t == CashTypeBank || t == CashTypeEwallet
}

type CashAccount struct {
	ID            string
	Code          string
	Name          string
	Type          CashAccountType
	BankName      string
	AccountNumber string
	AccountHolder string
	Balance       decimal.Decimal
	IsActive      bool
	IsSystem      bool
	// HasEntries: the type can no longer change.
	HasEntries bool
	CreatedAt  time.Time
}

// CashAccountInput creates or edits an account; Opening is only read on create.
type CashAccountInput struct {
	Code          string
	Name          string
	Type          CashAccountType
	BankName      string
	AccountNumber string
	AccountHolder string
	Opening       decimal.Decimal
}

type CashEntryType string

const (
	CashOpening         CashEntryType = "opening"
	CashSupplierPayment CashEntryType = "supplier_payment"
	CashSupplierRefund  CashEntryType = "supplier_refund"
	CashReversal        CashEntryType = "reversal"
)

// CashEntry is one ledger row; Amount is signed.
type CashEntry struct {
	ID              string
	CashAccountID   string
	EntryType       CashEntryType
	Amount          decimal.Decimal
	BalanceAfter    decimal.Decimal
	ReferenceType   string
	ReferenceID     *string
	ReferenceNumber string
	OccurredAt      time.Time
	BusinessDate    time.Time
	UserID          *string
	UserName        string
	Notes           string
}

type CashEntryFilter struct {
	AccountID string
	From, To  *time.Time
	Page      int
	Limit     int
}

type CashEntryList struct {
	Items   []CashEntry
	HasMore bool
}

// Reference types of the documents that move cash.
const (
	RefSupplierPayment = "supplier_payment"
	RefPurchaseReturn  = "purchase_return"
	RefCashAccount     = "cash_account"
)
