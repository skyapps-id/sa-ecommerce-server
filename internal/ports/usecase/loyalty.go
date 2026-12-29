package usecase

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// LoyaltyUsecase is points and tiers (RFC 0015).
type LoyaltyUsecase interface {
	OrderLoyalty
	SaveSettings(ctx context.Context, in entity.LoyaltySettings) (*entity.LoyaltySettings, error)
	// Status is where a customer stands in the current year.
	Status(ctx context.Context, customerID string) (*entity.LoyaltyStatus, error)
}

// OrderLoyalty is what the order flow needs: read the settings first, then
// award in the transaction that completes the orders.
type OrderLoyalty interface {
	Settings(ctx context.Context) (*entity.LoyaltySettings, error)
	Award(ctx context.Context, tx *gorm.DB, s *entity.LoyaltySettings, orders []*entity.Order) error
}

// CustomerUsecase is the admin's view of shoppers.
type CustomerUsecase interface {
	List(ctx context.Context, f entity.CustomerFilter) (rows []entity.CustomerRow, hasMore bool, err error)
	Get(ctx context.Context, id string) (*entity.CustomerDetail, error)
}
