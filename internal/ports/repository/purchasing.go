package repository

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// CashRepository stores cash & bank accounts and their ledger (RFC 0012 §1–2).
type CashRepository interface {
	ListAccounts(ctx context.Context, activeOnly bool) ([]entity.CashAccount, error)
	GetAccount(ctx context.Context, tx *gorm.DB, id string) (*entity.CashAccount, error)
	CreateAccount(ctx context.Context, tx *gorm.DB, a *entity.CashAccount) error
	UpdateAccount(ctx context.Context, tx *gorm.DB, a *entity.CashAccount) error
	SetAccountActive(ctx context.Context, tx *gorm.DB, id string, active bool) error
	// LockAccounts locks accounts FOR NO KEY UPDATE in id order. Take document
	// numbers first: the account is the last thing a document waits for.
	LockAccounts(ctx context.Context, tx *gorm.DB, ids []string) (map[string]*entity.CashAccount, error)
	SetBalance(ctx context.Context, tx *gorm.DB, id string, balance decimal.Decimal) error
	CreateEntry(ctx context.Context, tx *gorm.DB, e *entity.CashEntry) error
	// EntriesByReference lists a document's entries, reversals excluded; locked when tx is given.
	EntriesByReference(ctx context.Context, tx *gorm.DB, refType, refID string) ([]entity.CashEntry, error)
	Entries(ctx context.Context, f entity.CashEntryFilter) (*entity.CashEntryList, error)
}

// PurchasingRepository stores suppliers, purchases, supplier payments and
// purchase returns (RFC 0011).
type PurchasingRepository interface {
	ListSuppliers(ctx context.Context, f entity.SupplierFilter) (*entity.SupplierList, error)
	GetSupplier(ctx context.Context, tx *gorm.DB, id string) (*entity.Supplier, error)
	// SupplierByCode ignores case; the debt is not read.
	SupplierByCode(ctx context.Context, tx *gorm.DB, code string) (*entity.Supplier, error)
	SupplierNameTaken(ctx context.Context, tx *gorm.DB, name string) (bool, error)
	CreateSupplier(ctx context.Context, tx *gorm.DB, s *entity.Supplier) error
	UpdateSupplier(ctx context.Context, tx *gorm.DB, s *entity.Supplier) error
	SetSupplierActive(ctx context.Context, tx *gorm.DB, id string, active bool) error
	DeleteSupplier(ctx context.Context, tx *gorm.DB, id string) error
	SupplierUsed(ctx context.Context, tx *gorm.DB, id string) (bool, error)

	ListPurchases(ctx context.Context, f entity.PurchaseFilter) (*entity.PurchaseList, error)
	GetPurchase(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.Purchase, error)
	SavePurchase(ctx context.Context, tx *gorm.DB, p *entity.Purchase, create bool) error
	// SetPurchasePosted writes the posted header, the computed lines and the number.
	SetPurchasePosted(ctx context.Context, tx *gorm.DB, p *entity.Purchase) error
	SetPurchaseStatus(ctx context.Context, tx *gorm.DB, p *entity.Purchase) error
	DeletePurchase(ctx context.Context, tx *gorm.DB, id string) error
	// InvoiceNoUsed lists other purchases of the supplier with this invoice number.
	InvoiceNoUsed(ctx context.Context, tx *gorm.DB, supplierID, invoiceNo, exceptID string) ([]string, error)
	// LockOpenPurchases locks a supplier's posted purchases still owed, oldest due first.
	LockOpenPurchases(ctx context.Context, tx *gorm.DB, supplierID string) ([]entity.Purchase, error)
	AddPaid(ctx context.Context, tx *gorm.DB, purchaseID string, amount decimal.Decimal) error
	// SetLastPurchase stores the variant's last purchase cost per base unit,
	// returning the previous one.
	SetLastPurchase(ctx context.Context, tx *gorm.DB, variantID string, cost decimal.Decimal, day time.Time) (*decimal.Decimal, error)
	// VariantPrices reads selling prices, for the price alerts after posting.
	VariantPrices(ctx context.Context, tx *gorm.DB, ids []string) (map[string]entity.PriceAlert, error)
	// LastPurchaseCosts reads last purchase costs per base unit.
	LastPurchaseCosts(ctx context.Context, tx *gorm.DB, ids []string) (map[string]decimal.Decimal, error)
	// FIFOLayersIntact reports whether the FIFO layers of these receipts were never consumed.
	FIFOLayersIntact(ctx context.Context, tx *gorm.DB, movementIDs []string) (bool, error)

	ListPayments(ctx context.Context, f entity.SupplierPaymentFilter) (*entity.SupplierPaymentList, error)
	GetPayment(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.SupplierPayment, error)
	PaymentByClientID(ctx context.Context, tx *gorm.DB, clientID string) (*entity.SupplierPayment, error)
	CreatePayment(ctx context.Context, tx *gorm.DB, p *entity.SupplierPayment) error
	VoidPayment(ctx context.Context, tx *gorm.DB, id, actor, reason string, at time.Time) error
	// PaymentsOf lists the posted payments allocated to a purchase.
	PaymentsOf(ctx context.Context, tx *gorm.DB, purchaseID string) ([]entity.SupplierPayment, error)

	Payables(ctx context.Context, today time.Time) ([]entity.Payable, error)

	ListReturns(ctx context.Context, f entity.StockDocFilter) (*entity.PurchaseReturnList, error)
	GetReturn(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.PurchaseReturn, error)
	SaveReturn(ctx context.Context, tx *gorm.DB, r *entity.PurchaseReturn, create bool) error
	SetReturnPosted(ctx context.Context, tx *gorm.DB, r *entity.PurchaseReturn) error
	SetReturnStatus(ctx context.Context, tx *gorm.DB, id string, status entity.DocStatus) error
	DeleteReturn(ctx context.Context, tx *gorm.DB, id string) error
	// PurchaseLinePrice is the cost per base unit a purchase paid for a variant (nil if absent).
	PurchaseLinePrice(ctx context.Context, tx *gorm.DB, purchaseID, variantID string) (*decimal.Decimal, error)
}
