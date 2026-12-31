package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// CashUsecase keeps cash & bank accounts (RFC 0012 §1–2). actor is the signed-in admin.
type CashUsecase interface {
	Accounts(ctx context.Context, activeOnly bool) ([]entity.CashAccount, error)
	// SaveAccount creates (id "", with an opening balance) or edits an account.
	SaveAccount(ctx context.Context, actor, id string, in entity.CashAccountInput) (*entity.CashAccount, error)
	SetAccountActive(ctx context.Context, id string, active bool) (*entity.CashAccount, error)
	Entries(ctx context.Context, f entity.CashEntryFilter) (*entity.CashEntryList, error)
}

// PurchasingUsecase is RFC 0011: suppliers, purchases, supplier payments and
// purchase returns. actor is the signed-in admin.
type PurchasingUsecase interface {
	TaxSettings(ctx context.Context) (entity.TaxSettings, error)
	SaveTaxSettings(ctx context.Context, in entity.TaxSettings) (entity.TaxSettings, error)

	ListSuppliers(ctx context.Context, f entity.SupplierFilter) (*entity.SupplierList, error)
	GetSupplier(ctx context.Context, id string) (*entity.Supplier, error)
	// SaveSupplier creates (id "") or edits a supplier; an empty code is numbered SUP-0001.
	SaveSupplier(ctx context.Context, id string, in entity.Supplier) (*entity.Supplier, error)
	SetSupplierActive(ctx context.Context, id string, active bool) (*entity.Supplier, error)
	DeleteSupplier(ctx context.Context, id string) error

	// SupplierImportTemplate and ImportSuppliers are RFC 0024; without commit nothing is saved.
	SupplierImportTemplate() entity.ImportTemplate
	ImportSuppliers(ctx context.Context, data []byte, commit bool) (*entity.ImportResult, error)

	ListPurchases(ctx context.Context, f entity.PurchaseFilter) (*entity.PurchaseList, error)
	GetPurchase(ctx context.Context, id string) (*entity.Purchase, error)
	// CalculatePurchase prices a purchase without saving it (the form's preview).
	CalculatePurchase(ctx context.Context, in entity.PurchaseInput) (*entity.Purchase, error)
	SavePurchase(ctx context.Context, actor, id string, in entity.PurchaseInput) (*entity.Purchase, error)
	PostPurchase(ctx context.Context, actor, id string) (*entity.Purchase, error)
	CancelPurchase(ctx context.Context, id string) (*entity.Purchase, error)
	DeletePurchase(ctx context.Context, id string) error
	VoidPurchase(ctx context.Context, actor, id, reason string) (*entity.Purchase, error)

	Payables(ctx context.Context) ([]entity.Payable, entity.PayableTotals, error)
	ListPayments(ctx context.Context, f entity.SupplierPaymentFilter) (*entity.SupplierPaymentList, error)
	GetPayment(ctx context.Context, id string) (*entity.SupplierPayment, error)
	CreatePayment(ctx context.Context, actor string, in entity.SupplierPaymentInput) (*entity.SupplierPayment, error)
	VoidPayment(ctx context.Context, actor, id, reason string) (*entity.SupplierPayment, error)

	ListReturns(ctx context.Context, f entity.StockDocFilter) (*entity.PurchaseReturnList, error)
	GetReturn(ctx context.Context, id string) (*entity.PurchaseReturn, error)
	SaveReturn(ctx context.Context, actor, id string, in entity.PurchaseReturnInput) (*entity.PurchaseReturn, error)
	PostReturn(ctx context.Context, actor, id string) (*entity.PurchaseReturn, error)
	CancelReturn(ctx context.Context, id string) (*entity.PurchaseReturn, error)
	DeleteReturn(ctx context.Context, id string) error
}
