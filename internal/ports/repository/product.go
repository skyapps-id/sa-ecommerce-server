package repository

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

type ProductRepository interface {
	FindAll(ctx context.Context, filter entity.ProductFilter) (*entity.ProductListResult, error)
	// FindRelated returns storefront products to compare with this one, unsorted.
	FindRelated(ctx context.Context, id string) ([]entity.RelatedProduct, error)
	// FindByID and FindBySlug load the category, variants, images and specifications.
	FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Product, error)
	FindBySlug(ctx context.Context, slug string) (*entity.Product, error)
	SlugTaken(ctx context.Context, tx *gorm.DB, slug, exceptID string) (bool, error)
	// Create assigns p.ID and saves the specifications, as Update does; variants and images are saved separately.
	Create(ctx context.Context, tx *gorm.DB, p *entity.Product) error
	Update(ctx context.Context, tx *gorm.DB, p *entity.Product) error
	Delete(ctx context.Context, tx *gorm.DB, id string) error
	// SetShopOnly changes ShopOnly of these products and returns the ids left as
	// they were because they have no shop link.
	SetShopOnly(ctx context.Context, tx *gorm.DB, ids []string, shopOnly bool) ([]string, error)

	// SKUsTaken returns which of skus belong to a variant outside exceptIDs.
	SKUsTaken(ctx context.Context, tx *gorm.DB, skus []string, exceptIDs []string) ([]string, error)
	// BarcodesTaken is SKUsTaken for barcodes.
	BarcodesTaken(ctx context.Context, tx *gorm.DB, barcodes []string, exceptIDs []string) ([]string, error)
	// ProductsBySKU maps those of skus that exist to their product's id.
	ProductsBySKU(ctx context.Context, tx *gorm.DB, skus []string) (map[string]string, error)
	// IDBySlug is the product with this slug in the default language, "" without one.
	IDBySlug(ctx context.Context, tx *gorm.DB, slug string) (string, error)
	// UnitIDs maps the upper-case codes of active units to their ids.
	UnitIDs(ctx context.Context) (map[string]string, error)
	// CreateVariant assigns v.ID; stock is posted separately (RFC 0010).
	CreateVariant(ctx context.Context, tx *gorm.DB, v *entity.ProductVariant) error
	UpdateVariant(ctx context.Context, tx *gorm.DB, v *entity.ProductVariant) error
	// ReplaceVariantUnits sets a variant's extra units.
	ReplaceVariantUnits(ctx context.Context, tx *gorm.DB, variantID string, units []entity.VariantUnit) error
	DeleteVariants(ctx context.Context, tx *gorm.DB, ids []string) error
	ReplaceImages(ctx context.Context, tx *gorm.DB, productID string, images []entity.ProductImage) error
}
