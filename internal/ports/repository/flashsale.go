package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

type FlashSaleRepository interface {
	// FindAll lists sessions with their items, latest start first, at most limit.
	FindAll(ctx context.Context, limit int) ([]entity.FlashSale, error)
	// FindByID loads the session with its items; ErrRecordNotFound when missing.
	FindByID(ctx context.Context, tx *gorm.DB, id string) (*entity.FlashSale, error)
	// FindCurrent is the active session running at now, else the next active
	// one starting before upTo; ErrRecordNotFound when neither.
	FindCurrent(ctx context.Context, now, upTo time.Time) (*entity.FlashSale, error)
	// LockSchedule serialises schedule changes until tx ends, so two saves
	// cannot both pass the overlap check.
	LockSchedule(ctx context.Context, tx *gorm.DB) error
	// Overlapping lists the active sessions, other than s, sharing time with s.
	Overlapping(ctx context.Context, tx *gorm.DB, s *entity.FlashSale) ([]entity.FlashSale, error)
	// Create assigns the session's and its items' IDs.
	Create(ctx context.Context, tx *gorm.DB, s *entity.FlashSale) error
	// Update saves the session and its items: items are matched by variant,
	// so an item keeps its ID; items no longer listed are deleted.
	Update(ctx context.Context, tx *gorm.DB, s *entity.FlashSale) error
	Delete(ctx context.Context, tx *gorm.DB, id string) error
	// HasOrders is whether any order item was sold under the session.
	HasOrders(ctx context.Context, tx *gorm.DB, id string) (bool, error)
	// Variants loads the given variants with their product; missing ones are left out.
	Variants(ctx context.Context, tx *gorm.DB, ids []string) ([]entity.FlashVariant, error)
	// SearchVariants finds variants of products not archived by product name
	// or SKU, at most limit.
	SearchVariants(ctx context.Context, query string, limit int) ([]entity.FlashVariant, error)
	// Claim adds qty to the item's sold count if its session is live and the
	// quota allows it; ok is false otherwise (RFC 0009 §3).
	Claim(ctx context.Context, tx *gorm.DB, itemID string, qty int) (ok bool, err error)
	// Release gives back the quota the order's items took.
	Release(ctx context.Context, tx *gorm.DB, orderID string) error
}
