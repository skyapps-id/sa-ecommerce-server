package repository

import (
	"context"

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
	// CreateReturn writes a return and adds it to what its sale's lines gave back.
	CreateReturn(ctx context.Context, tx *gorm.DB, r *entity.StoreSaleReturn) error
	// Units are what each variant is counted in, the base unit first.
	Units(ctx context.Context, variantIDs []string) (map[string][]entity.VariantUnit, error)
}
