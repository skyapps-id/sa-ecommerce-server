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
	// ones deleted. A new variant's InitialStock is posted as an opening
	// adjustment by actor; afterwards stock only changes through stock
	// documents (RFC 0010).
	Create(ctx context.Context, actor string, in entity.Product) (*entity.Product, error)
	Update(ctx context.Context, actor string, in entity.Product) (*entity.Product, error)
	// ImportTemplate and Import are RFC 0024; without commit nothing is saved.
	ImportTemplate() entity.ImportTemplate
	Import(ctx context.Context, actor string, data []byte, commit bool) (*entity.ImportResult, error)
	Delete(ctx context.Context, id string) error
	// SetShopOnly moves products to the online shops alone, or back to the
	// website. It returns the ids left as they were for want of a shop link.
	SetShopOnly(ctx context.Context, ids []string, shopOnly bool) ([]string, error)

	// Storefront
	// PublicList resolves categorySlug (active categories only) and lists
	// products the storefront may show.
	PublicList(ctx context.Context, categorySlug string, filter entity.ProductFilter) (*entity.ProductListResult, error)
	// PublicRelated lists products like this one, the closest first.
	PublicRelated(ctx context.Context, id string) ([]entity.ProductSummary, error)
	// GetPublicBySlug keeps active variants only; hidden products are not found.
	GetPublicBySlug(ctx context.Context, slug string) (*entity.Product, error)
	// GetPublic is GetPublicBySlug by id.
	GetPublic(ctx context.Context, id string) (*entity.Product, error)
}
