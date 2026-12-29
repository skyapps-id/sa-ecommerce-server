package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

type ProductUsecase interface {
	// Admin
	List(ctx context.Context, filter entity.ProductFilter) (*entity.ProductListResult, error)
	Get(ctx context.Context, id string) (*entity.Product, error)
	// Create and Update save the product with its variants and images. On
	// update, variants with an ID are changed, new ones created and missing
	// ones deleted; stock only changes through AdjustStock.
	Create(ctx context.Context, in entity.Product) (*entity.Product, error)
	Update(ctx context.Context, in entity.Product) (*entity.Product, error)
	Delete(ctx context.Context, id string) error
	AdjustStock(ctx context.Context, variantID string, delta int, note string) (*entity.ProductVariant, error)
	// StockMovements pages a variant's stock ledger, newest first.
	StockMovements(ctx context.Context, variantID string, page, limit int) (*entity.StockMovementList, error)

	// Storefront
	// PublicList resolves categorySlug (active categories only) and lists
	// products the storefront may show.
	PublicList(ctx context.Context, categorySlug string, filter entity.ProductFilter) (*entity.ProductListResult, error)
	// GetPublicBySlug keeps active variants only; hidden products are not found.
	GetPublicBySlug(ctx context.Context, slug string) (*entity.Product, error)
}
