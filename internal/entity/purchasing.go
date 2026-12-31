package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Purchasing (RFC 0011): suppliers, purchases, supplier payments and
// purchase returns.

const (
	RefPurchase = "purchase"

	DocPurchase        DocType = "PURCHASE"
	DocPurchaseReturn  DocType = "PURCHASE_RETURN"
	DocSupplierPayment DocType = "SUPPLIER_PAYMENT"
	DocSupplier        DocType = "SUPPLIER"
)

type Supplier struct {
	ID              string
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
	// Debt is what the store still owes (posted credit purchases).
	Debt      decimal.Decimal
	CreatedAt time.Time
}

type SupplierFilter struct {
	Search string
	// Active: nil lists all.
	Active *bool
	Page   int
	Limit  int
}

type SupplierList struct {
	Items   []Supplier
	HasMore bool
}

type DiscountKind string

const (
	DiscountAmount  DiscountKind = "amount"
	DiscountPercent DiscountKind = "percent"
)

func (k DiscountKind) Valid() bool { return k == DiscountAmount || k == DiscountPercent }

// TaxMode is how the supplier's invoice shows VAT.
type TaxMode string

const (
	TaxNone     TaxMode = "none"
	TaxIncluded TaxMode = "included"
	TaxExcluded TaxMode = "excluded"
)

func (m TaxMode) Valid() bool { return m == TaxNone || m == TaxIncluded || m == TaxExcluded }

type PaymentType string

const (
	PayCash   PaymentType = "cash"
	PayCredit PaymentType = "credit"
)

func (t PaymentType) Valid() bool { return t == PayCash || t == PayCredit }

type PurchaseStatus string

const (
	PurchaseDraft     PurchaseStatus = "draft"
	PurchasePosted    PurchaseStatus = "posted"
	PurchaseCancelled PurchaseStatus = "cancelled"
	PurchaseVoided    PurchaseStatus = "voided"
)

func (s PurchaseStatus) Valid() bool {
	switch s {
	case PurchaseDraft, PurchasePosted, PurchaseCancelled, PurchaseVoided:
		return true
	}
	return false
}

// PayStatus is derived from paid_amount.
type PayStatus string

const (
	PayUnpaid  PayStatus = "unpaid"
	PayPartial PayStatus = "partial"
	PayPaid    PayStatus = "paid"
)

func (s PayStatus) Valid() bool { return s == PayUnpaid || s == PayPartial || s == PayPaid }

func PayStatusOf(total, paid decimal.Decimal) PayStatus {
	switch {
	case paid.GreaterThanOrEqual(total):
		return PayPaid
	case paid.Sign() > 0:
		return PayPartial
	}
	return PayUnpaid
}

type PurchaseLine struct {
	ID            string
	LineNumber    int
	VariantID     string
	UnitID        string
	Factor        decimal.Decimal
	Qty           decimal.Decimal
	BonusQty      decimal.Decimal
	UnitPrice     decimal.Decimal
	DiscountKind  DiscountKind
	DiscountValue decimal.Decimal
	TaxRate       decimal.Decimal
	BatchCode     string
	ExpiryDate    *time.Time
	BatchID       *string
	// Computed (RFC 0011 §3).
	LineAmount     decimal.Decimal
	TaxAmount      decimal.Decimal
	ShippingAmount decimal.Decimal
	UnitCostBase   decimal.Decimal
	Item           DocLineItem
}

type Purchase struct {
	// BranchID follows the warehouse.
	BranchID          string
	ID                string
	Number            *string
	SupplierID        *string
	Supplier          string
	SupplierInvoiceNo string
	WarehouseID       string
	Warehouse         string
	BusinessDate      time.Time
	Status            PurchaseStatus
	DiscountKind      DiscountKind
	DiscountValue     decimal.Decimal
	ShippingAmount    decimal.Decimal
	TaxMode           TaxMode
	TaxEnabled        bool
	TaxInvoiceAmount  *decimal.Decimal
	TaxAdjustment     decimal.Decimal
	SubtotalAmount    decimal.Decimal
	DiscountAmount    decimal.Decimal
	TaxAmount         decimal.Decimal
	TotalAmount       decimal.Decimal
	PaymentType       PaymentType
	CashAccountID     *string
	CashAccount       string
	DueDate           *time.Time
	PaidAmount        decimal.Decimal
	Notes             string
	CreatedBy         *string
	CreatedName       string
	PostedBy          *string
	PostedName        string
	PostedAt          *time.Time
	VoidedBy          *string
	VoidedName        string
	VoidedAt          *time.Time
	VoidReason        string
	CreatedAt         time.Time
	Lines             []PurchaseLine
	Payments          []PaymentAllocationRow
	// Warnings are not errors: a supplier invoice number used before.
	Warnings []string
	// PriceAlerts are set right after posting.
	PriceAlerts []PriceAlert
}

func (p *Purchase) PayStatus() PayStatus { return PayStatusOf(p.TotalAmount, p.PaidAmount) }

// PriceAlert is a variant whose selling price is below its new cost, or whose
// margin fell, after a purchase.
type PriceAlert struct {
	VariantID    string
	ProductID    string
	ProductName  string
	SKU          string
	VariantLabel string
	Price        decimal.Decimal
	OldCost      *decimal.Decimal
	NewCost      decimal.Decimal
}

// PaymentAllocationRow is one payment of a purchase, for its detail page.
type PaymentAllocationRow struct {
	PaymentID    string
	Number       string
	BusinessDate time.Time
	Method       PaymentMethod
	Amount       decimal.Decimal
	Status       PaymentStatus
}

type PurchaseLineInput struct {
	VariantID     string
	UnitID        string
	Qty           decimal.Decimal
	BonusQty      decimal.Decimal
	UnitPrice     decimal.Decimal
	DiscountKind  DiscountKind
	DiscountValue decimal.Decimal
	// TaxRate nil = the store's purchase tax rate.
	TaxRate    *decimal.Decimal
	BatchCode  string
	ExpiryDate *time.Time
}

type PurchaseInput struct {
	SupplierID        *string
	SupplierInvoiceNo string
	WarehouseID       string
	BusinessDate      *time.Time
	DiscountKind      DiscountKind
	DiscountValue     decimal.Decimal
	ShippingAmount    decimal.Decimal
	TaxMode           TaxMode
	TaxInvoiceAmount  *decimal.Decimal
	PaymentType       PaymentType
	CashAccountID     *string
	DueDate           *time.Time
	Notes             string
	Lines             []PurchaseLineInput
}

type PurchaseFilter struct {
	// Statuses and PayStatuses keep purchases in any of these; empty keeps all.
	Statuses    []PurchaseStatus
	PayStatuses []PayStatus
	SupplierID  string
	// Open lists posted purchases still owed, oldest due first.
	Open   bool
	Search string
	Page   int
	Limit  int
}

type PurchaseSummary struct {
	ID                string
	Number            *string
	Supplier          string
	SupplierInvoiceNo string
	Warehouse         string
	BusinessDate      time.Time
	Status            PurchaseStatus
	PaymentType       PaymentType
	TotalAmount       decimal.Decimal
	PaidAmount        decimal.Decimal
	DueDate           *time.Time
	Lines             int
	CreatedAt         time.Time
	Branch            string
}

type PurchaseList struct {
	Items   []PurchaseSummary
	HasMore bool
}

// --- Supplier payments ----------------------------------------------------------

type PaymentMethod string

const (
	MethodCash     PaymentMethod = "cash"
	MethodTransfer PaymentMethod = "transfer"
	MethodOther    PaymentMethod = "other"
	MethodReturn   PaymentMethod = "return"
)

// Valid is what an admin may choose; return is made by purchase returns.
func (m PaymentMethod) Valid() bool {
	return m == MethodCash || m == MethodTransfer || m == MethodOther
}

type PaymentStatus string

const (
	PaymentPosted PaymentStatus = "posted"
	PaymentVoided PaymentStatus = "voided"
)

func (s PaymentStatus) Valid() bool { return s == PaymentPosted || s == PaymentVoided }

type PaymentAllocation struct {
	PurchaseID string
	Number     string
	Amount     decimal.Decimal
}

type SupplierPayment struct {
	ID string
	// BranchID is nil when a shared account paid several branches at once.
	BranchID      *string
	ClientID      string
	Number        string
	SupplierID    *string
	Supplier      string
	BusinessDate  time.Time
	Method        PaymentMethod
	Reference     string
	Amount        decimal.Decimal
	CashAccountID *string
	CashAccount   string
	Status        PaymentStatus
	Notes         string
	VoidReason    string
	CreatedBy     *string
	CreatedName   string
	VoidedAt      *time.Time
	CreatedAt     time.Time
	Allocations   []PaymentAllocation
	// Branch is empty when it paid several branches.
	Branch string
}

type PaymentAllocationInput struct {
	PurchaseID string
	Amount     decimal.Decimal
}

type SupplierPaymentInput struct {
	ClientID   string
	SupplierID string
	// BranchID pays only what this branch owes; empty is every branch.
	BranchID      string
	BusinessDate  *time.Time
	Method        PaymentMethod
	Reference     string
	Amount        decimal.Decimal
	CashAccountID string
	Notes         string
	// Allocations empty = oldest due first.
	Allocations []PaymentAllocationInput
}

type SupplierPaymentFilter struct {
	// Statuses keeps payments in any of these; empty keeps all.
	Statuses   []PaymentStatus
	SupplierID string
	Search     string
	Page       int
	Limit      int
}

type SupplierPaymentList struct {
	Items   []SupplierPayment
	HasMore bool
}

// Payable is one supplier's debt.
type Payable struct {
	SupplierID   string
	SupplierCode string
	Supplier     string
	Debt         decimal.Decimal
	Overdue      decimal.Decimal
	DueSoon      decimal.Decimal
	Invoices     int
	NextDue      *time.Time
	// Branch names the branches that owe, joined.
	Branch string
}

type PayableTotals struct {
	Debt    decimal.Decimal
	Overdue decimal.Decimal
	DueSoon decimal.Decimal
}

// --- Purchase returns -----------------------------------------------------------

type ReturnSettlement string

const (
	SettleReduceDebt  ReturnSettlement = "reduce_debt"
	SettleCashRefund  ReturnSettlement = "cash_refund"
	SettleReplacement ReturnSettlement = "replacement"
)

func (s ReturnSettlement) Valid() bool {
	return s == SettleReduceDebt || s == SettleCashRefund || s == SettleReplacement
}

type PurchaseReturnLine struct {
	ID           string
	LineNumber   int
	VariantID    string
	BatchID      *string
	UnitID       string
	Factor       decimal.Decimal
	Qty          decimal.Decimal
	UnitValue    decimal.Decimal
	LineAmount   decimal.Decimal
	UnitCostBase *decimal.Decimal
	Item         DocLineItem
}

type PurchaseReturn struct {
	BranchID            string
	ID                  string
	Number              *string
	SupplierID          string
	Supplier            string
	WarehouseID         string
	Warehouse           string
	PurchaseID          *string
	PurchaseNumber      string
	BusinessDate        time.Time
	Settlement          ReturnSettlement
	RefundCashAccountID *string
	RefundCashAccount   string
	TotalAmount         decimal.Decimal
	CogsAmount          decimal.Decimal
	Status              DocStatus
	SupplierPaymentID   *string
	Notes               string
	CreatedBy           *string
	CreatedName         string
	PostedBy            *string
	PostedName          string
	PostedAt            *time.Time
	CreatedAt           time.Time
	Lines               []PurchaseReturnLine
}

type PurchaseReturnLineInput struct {
	VariantID string
	UnitID    string
	BatchID   *string
	Qty       decimal.Decimal
	// UnitValue nil = the purchase's price, else the last purchase cost.
	UnitValue *decimal.Decimal
}

type PurchaseReturnInput struct {
	SupplierID          string
	WarehouseID         string
	PurchaseID          *string
	BusinessDate        *time.Time
	Settlement          ReturnSettlement
	RefundCashAccountID *string
	Notes               string
	Lines               []PurchaseReturnLineInput
}

type PurchaseReturnSummary struct {
	ID           string
	Number       *string
	Supplier     string
	Warehouse    string
	BusinessDate time.Time
	Settlement   ReturnSettlement
	TotalAmount  decimal.Decimal
	Status       DocStatus
	Lines        int
	CreatedAt    time.Time
	Branch       string
}

type PurchaseReturnList struct {
	Items   []PurchaseReturnSummary
	HasMore bool
}

// SettingTax is the store_settings key of TaxSettings.
const SettingTax = "tax"

// TaxSettings is the store's VAT status (RFC 0011 §4).
type TaxSettings struct {
	// TaxEnabled: the store is PKP, so input VAT is credited, not a cost.
	TaxEnabled      bool            `json:"tax_enabled"`
	PurchaseTaxRate decimal.Decimal `json:"purchase_tax_rate"`
}

func DefaultTaxSettings() TaxSettings {
	return TaxSettings{PurchaseTaxRate: decimal.NewFromInt(11)}
}
