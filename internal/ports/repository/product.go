package repository

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

type ProductRepository interface {
	FindAll(ctx context.Context, filter entity.ProductFilter) (*entity.ProductListResult, error)
	// FindByID and FindBySlug load the category, variants and images.
	FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Product, error)
	FindBySlug(ctx context.Context, slug string) (*entity.Product, error)
	SlugTaken(ctx context.Context, tx *gorm.DB, slug, exceptID string) (bool, error)
	// Create assigns p.ID; variants and images are saved separately.
	Create(ctx context.Context, tx *gorm.DB, p *entity.Product) error
	Update(ctx context.Context, tx *gorm.DB, p *entity.Product) error
	Delete(ctx context.Context, tx *gorm.DB, id string) error

	// SKUsTaken returns which of skus belong to a variant outside exceptIDs.
	SKUsTaken(ctx context.Context, tx *gorm.DB, skus []string, exceptIDs []string) ([]string, error)
	// CreateVariant assigns v.ID and stores v.StockOnHand as given.
	CreateVariant(ctx context.Context, tx *gorm.DB, v *entity.ProductVariant) error
	// UpdateVariant never touches stock columns.
	UpdateVariant(ctx context.Context, tx *gorm.DB, v *entity.ProductVariant) error
	DeleteVariants(ctx context.Context, tx *gorm.DB, ids []string) error
	ReplaceImages(ctx context.Context, tx *gorm.DB, productID string, images []entity.ProductImage) error
}

type StockRepository interface {
	FindVariant(ctx context.Context, tx *gorm.DB, id string) (*entity.ProductVariant, error)
	// AdjustOnHand adds delta to stock_on_hand unless it would fall below
	// stock_reserved; ok is false when refused.
	AdjustOnHand(ctx context.Context, tx *gorm.DB, variantID string, delta int) (ok bool, err error)
	// Record assigns m.ID.
	Record(ctx context.Context, tx *gorm.DB, m *entity.StockMovement) error
	// Movements pages a variant's ledger newest first, each with the stock
	// right after it (counted back from the variant's current stock).
	Movements(ctx context.Context, tx *gorm.DB, variantID string, page, limit int) (items []entity.StockMovement, hasMore bool, err error)

	// Reserve holds qty for an order if that much is available and the variant
	// is active; ok is false when refused (RFC 0004 §2).
	Reserve(ctx context.Context, tx *gorm.DB, variantID string, qty int) (ok bool, err error)
	// Release gives a reservation back.
	Release(ctx context.Context, tx *gorm.DB, variantID string, qty int) error
	// Commit turns a reservation into a sale: on hand and reserved both drop by qty.
	Commit(ctx context.Context, tx *gorm.DB, variantID string, qty int) error
}
