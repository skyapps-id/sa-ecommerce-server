package usecase

import (
	"context"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// LoyaltyUsecase is points and tiers (RFC 0015).
type LoyaltyUsecase interface {
	OrderLoyalty
	SaveSettings(ctx context.Context, in entity.LoyaltySettings) (*entity.LoyaltySettings, error)
	StoreLoyalty
	// Status is where a customer stands in the current year.
	Status(ctx context.Context, customerID string) (*entity.LoyaltyStatus, error)
}

// OrderLoyalty is what the order flow needs: read the settings first, then
// award in the transaction that completes the orders.
type OrderLoyalty interface {
	Settings(ctx context.Context) (*entity.LoyaltySettings, error)
	Award(ctx context.Context, tx *gorm.DB, s *entity.LoyaltySettings, orders []*entity.Order) error
}

// StoreLoyalty is what store sales need, in the transaction that changes one.
type StoreLoyalty interface {
	// SyncSale brings the sale's points to what its goods are worth now.
	SyncSale(ctx context.Context, tx *gorm.DB, saleID, customerID string, worth decimal.Decimal) error
}

// CustomerUsecase is the admin's view of shoppers.
type CustomerUsecase interface {
	// Pick finds a customer for a store sale.
	Pick(ctx context.Context, search string, page, limit int) (rows []entity.CustomerBalance, hasMore bool, err error)
	// Save adds a customer (id "") or changes one; CUSTOMER_EXISTS. Someone with
	// an account keeps their own name, email and phone.
	Save(ctx context.Context, id string, in entity.CustomerInput) (*entity.CustomerBalance, error)
	List(ctx context.Context, f entity.CustomerFilter) (rows []entity.CustomerRow, hasMore bool, err error)
	Get(ctx context.Context, id string) (*entity.CustomerDetail, error)
}
