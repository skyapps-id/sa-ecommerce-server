package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// StoreSaleUsecase sells in a store (RFC 0029): goods leave the stock online
// orders are sold from, and the money comes in, when a sale is posted.
type StoreSaleUsecase interface {
	List(ctx context.Context, f entity.StoreSaleFilter) (*entity.StoreSaleList, error)
	Get(ctx context.Context, id string) (*entity.StoreSale, error)
	// Items are variants to sell, with what the warehouse has available.
	Items(ctx context.Context, warehouseID, search string) ([]entity.StoreItem, error)
	// Calculate prices a sale as posting would, without saving.
	Calculate(ctx context.Context, in entity.StoreSaleInput) (*entity.StoreSale, error)
	// Save creates a draft (id "") or replaces one; DOCUMENT_NOT_DRAFT.
	Save(ctx context.Context, actor, id string, in entity.StoreSaleInput) (*entity.StoreSale, error)
	// Post fails with INSUFFICIENT_STOCK when the goods are gone or held by
	// online orders, and with CREDIT_LIMIT_EXCEEDED.
	Post(ctx context.Context, actor, id string) (*entity.StoreSale, error)
	Cancel(ctx context.Context, id string) (*entity.StoreSale, error)
	Delete(ctx context.Context, id string) error
	// Void undoes a posted sale; STORE_SALE_HAS_RETURNS once goods came back,
	// STORE_SALE_HAS_PAYMENTS while later payments stand.
	Void(ctx context.Context, actor, id, reason string) (*entity.StoreSale, error)
	// Return takes goods back, off what is owed first, and pays the rest;
	// RETURN_QTY_EXCEEDED. It gives the sale.
	Return(ctx context.Context, actor, id string, in entity.StoreSaleReturnInput) (*entity.StoreSale, error)
}

// ReceivableUsecase keeps the buyers known in the stores, what they owe and
// what they pay later (RFC 0029).
type ReceivableUsecase interface {
	Buyers(ctx context.Context, f entity.StoreBuyerFilter) (*entity.StoreBuyerList, error)
	// SaveBuyer adds a buyer (id "") or changes one; STORE_BUYER_PHONE_TAKEN.
	SaveBuyer(ctx context.Context, id string, in entity.StoreBuyerInput) (*entity.StoreBuyer, error)
	Receivables(ctx context.Context) ([]entity.Receivable, entity.ReceivableTotals, error)
	// Debt is a buyer with the sales they still owe.
	Debt(ctx context.Context, buyerID string) (*entity.BuyerDebt, error)
	ListPayments(ctx context.Context, f entity.ReceivablePaymentFilter) (*entity.ReceivablePaymentList, error)
	GetPayment(ctx context.Context, id string) (*entity.ReceivablePayment, error)
	// Pay never takes more than is owed: PAYMENT_EXCEEDS_DEBT.
	Pay(ctx context.Context, actor string, in entity.ReceivablePaymentInput) (*entity.ReceivablePayment, error)
	VoidPayment(ctx context.Context, actor, id, reason string) (*entity.ReceivablePayment, error)
}
