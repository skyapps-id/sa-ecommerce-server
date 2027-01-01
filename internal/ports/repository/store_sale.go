package repository

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// StoreSaleRepository stores sales made in a store and their returns (RFC 0029).
type StoreSaleRepository interface {
	List(ctx context.Context, f entity.StoreSaleFilter) (*entity.StoreSaleList, error)
	// Get reads a sale with its lines and returns; lock holds the sale until commit.
	Get(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StoreSale, error)
	// Save writes a draft and replaces its lines.
	Save(ctx context.Context, tx *gorm.DB, s *entity.StoreSale, create bool) error
	// SetPosted writes the posted header, the computed lines and the number.
	SetPosted(ctx context.Context, tx *gorm.DB, s *entity.StoreSale) error
	SetStatus(ctx context.Context, tx *gorm.DB, s *entity.StoreSale) error
	Delete(ctx context.Context, tx *gorm.DB, id string) error
	// CreateReturn writes a return, adds it to what its sale's lines gave back and
	// takes its DebtAmount off what is owed.
	CreateReturn(ctx context.Context, tx *gorm.DB, r *entity.StoreSaleReturn) error
	// Units are what each variant is counted in, the base unit first.
	Units(ctx context.Context, variantIDs []string) (map[string][]entity.VariantUnit, error)

	Buyers(ctx context.Context, f entity.StoreBuyerFilter) (*entity.StoreBuyerList, error)
	// Buyer reads a buyer with their debt to every branch; lock holds them until commit.
	Buyer(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StoreBuyer, error)
	SaveBuyer(ctx context.Context, tx *gorm.DB, b *entity.StoreBuyer, create bool) error

	Receivables(ctx context.Context, today time.Time) ([]entity.Receivable, error)
	// OpenSales are what a buyer still owes, first due first; with tx they are
	// locked until commit. An empty branchID is every branch one may see.
	OpenSales(ctx context.Context, tx *gorm.DB, buyerID, branchID string) ([]entity.OpenSale, error)
	// AddOwed changes what is owed on a sale.
	AddOwed(ctx context.Context, tx *gorm.DB, saleID string, amount decimal.Decimal) error

	ListPayments(ctx context.Context, f entity.ReceivablePaymentFilter) (*entity.ReceivablePaymentList, error)
	GetPayment(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.ReceivablePayment, error)
	PaymentByClientID(ctx context.Context, clientID string) (*entity.ReceivablePayment, error)
	CreatePayment(ctx context.Context, tx *gorm.DB, p *entity.ReceivablePayment) error
	VoidPayment(ctx context.Context, tx *gorm.DB, id string, by *string, reason string, at time.Time) error
}
