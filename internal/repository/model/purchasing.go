package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// Purchasing & cash accounts (RFC 0011, RFC 0012 §1–2).

type CashAccount struct {
	ID            string `gorm:"primaryKey"`
	BranchID      *string
	Branch        string `gorm:"->;-:migration"`
	Code          string
	Name          string
	Type          string
	BankName      string
	AccountNumber string
	AccountHolder string
	Balance       decimal.Decimal
	IsActive      bool
	IsSystem      bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (CashAccount) TableName() string { return "cash_accounts" }

type CashAccountEntry struct {
	ID              string `gorm:"primaryKey"`
	CashAccountID   string
	EntryType       string
	Amount          decimal.Decimal
	BalanceAfter    decimal.Decimal
	ReferenceType   string
	ReferenceID     *string
	ReferenceNumber string
	OccurredAt      time.Time
	BusinessDate    time.Time
	UserID          *string
	Notes           string
	// ReconciliationID is only set by ticking.
	ReconciliationID *string `gorm:"<-:false"`
}

func (CashAccountEntry) TableName() string { return "cash_account_entries" }

type Supplier struct {
	ID              string `gorm:"primaryKey"`
	Code            string
	Name            string
	ContactName     string
	Phone           string
	Email           string
	Address         string
	TaxID           string
	PaymentTermDays int
	BankName        string
	BankAccountNo   string
	BankAccountName string
	Notes           string
	IsActive        bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (Supplier) TableName() string { return "suppliers" }

type Purchase struct {
	// BranchID is set by a trigger, from the warehouse.
	BranchID          string `gorm:"->"`
	ID                string `gorm:"primaryKey"`
	Number            *string
	SupplierID        *string
	SupplierInvoiceNo string
	WarehouseID       string
	BusinessDate      time.Time
	Status            string
	DiscountKind      string
	DiscountValue     decimal.Decimal
	ShippingAmount    decimal.Decimal
	TaxMode           string
	TaxEnabled        bool
	TaxInvoiceAmount  *decimal.Decimal
	TaxAdjustment     decimal.Decimal
	SubtotalAmount    decimal.Decimal
	DiscountAmount    decimal.Decimal
	TaxAmount         decimal.Decimal
	TotalAmount       decimal.Decimal
	PaymentType       string
	CashAccountID     *string
	DueDate           *time.Time
	PaidAmount        decimal.Decimal
	Notes             string
	CreatedBy         *string
	PostedBy          *string
	PostedAt          *time.Time
	VoidedBy          *string
	VoidedAt          *time.Time
	VoidReason        string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (Purchase) TableName() string { return "purchases" }

type PurchaseLine struct {
	ID             string `gorm:"primaryKey"`
	PurchaseID     string
	LineNumber     int
	VariantID      string
	UomID          string
	Factor         decimal.Decimal
	Qty            decimal.Decimal
	BonusQty       decimal.Decimal
	UnitPrice      decimal.Decimal
	DiscountKind   string
	DiscountValue  decimal.Decimal
	TaxRate        decimal.Decimal
	LineAmount     decimal.Decimal
	TaxAmount      decimal.Decimal
	ShippingAmount decimal.Decimal
	BatchCode      string
	ExpiryDate     *time.Time
	BatchID        *string
	UnitCostBase   decimal.Decimal
}

func (PurchaseLine) TableName() string { return "purchase_lines" }

type SupplierPayment struct {
	ID            string `gorm:"primaryKey"`
	BranchID      *string
	ClientID      string
	Number        string
	SupplierID    *string
	BusinessDate  time.Time
	Method        string
	Reference     string
	Amount        decimal.Decimal
	CashAccountID *string
	Status        string
	Notes         string
	VoidReason    string
	CreatedBy     *string
	VoidedBy      *string
	VoidedAt      *time.Time
	CreatedAt     time.Time
}

func (SupplierPayment) TableName() string { return "supplier_payments" }

type SupplierPaymentAllocation struct {
	SupplierPaymentID string `gorm:"primaryKey"`
	PurchaseID        string `gorm:"primaryKey"`
	Amount            decimal.Decimal
}

func (SupplierPaymentAllocation) TableName() string { return "supplier_payment_allocations" }

type PurchaseReturn struct {
	BranchID            string `gorm:"->"`
	ID                  string `gorm:"primaryKey"`
	Number              *string
	SupplierID          string
	WarehouseID         string
	PurchaseID          *string
	BusinessDate        time.Time
	Settlement          string
	RefundCashAccountID *string
	TotalAmount         decimal.Decimal
	CogsAmount          decimal.Decimal
	Status              string
	SupplierPaymentID   *string
	Notes               string
	CreatedBy           *string
	PostedBy            *string
	PostedAt            *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (PurchaseReturn) TableName() string { return "purchase_returns" }

type PurchaseReturnLine struct {
	ID               string `gorm:"primaryKey"`
	PurchaseReturnID string
	LineNumber       int
	VariantID        string
	BatchID          *string
	UomID            string
	Factor           decimal.Decimal
	Qty              decimal.Decimal
	UnitValue        decimal.Decimal
	LineAmount       decimal.Decimal
	UnitCostBase     *decimal.Decimal
}

func (PurchaseReturnLine) TableName() string { return "purchase_return_lines" }
