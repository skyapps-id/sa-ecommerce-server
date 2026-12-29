package usecase

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// OrderStock moves an online order's stock through the posting engine
// (RFC 0010 §7). Every method runs in the caller's transaction; o is locked.
type OrderStock interface {
	// Reserve holds every item in the online warehouse, or nothing. When stock
	// is short it returns the variant that lacks it and no error.
	Reserve(ctx context.Context, tx *gorm.DB, o *entity.Order) (shortVariantID string, err error)
	// Release gives an unpaid order's reservation back.
	Release(ctx context.Context, tx *gorm.DB, o *entity.Order) error
	// Issue turns the reservation into a sale and stores each item's cost.
	Issue(ctx context.Context, tx *gorm.DB, o *entity.Order) error
	// Restock puts a paid order's stock back at its original cost and batch.
	Restock(ctx context.Context, tx *gorm.DB, o *entity.Order) error
}
