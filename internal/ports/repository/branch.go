package repository

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// BranchRepository keeps the branches and what each ships with (RFC 0027). It
// only finds the branches ctx may reach.
type BranchRepository interface {
	// List has the head office first, then the active ones by name.
	List(ctx context.Context) ([]entity.Branch, error)
	// Get reads one, "" the head office; with tx it is locked FOR UPDATE.
	Get(ctx context.Context, tx *gorm.DB, id string) (*entity.Branch, error)
	CodeTaken(ctx context.Context, tx *gorm.DB, code, exceptID string) (bool, error)
	// Create also opens the branch's own cash account, which stays on as long as
	// the branch exists.
	Create(ctx context.Context, tx *gorm.DB, b *entity.Branch) error
	Update(ctx context.Context, tx *gorm.DB, b *entity.Branch) error
	SetActive(ctx context.Context, tx *gorm.DB, id string, active bool) error
	// Shippers are the active branches with an online warehouse, and what each
	// has of the variants.
	Shippers(ctx context.Context, tx *gorm.DB, variantIDs []string) ([]entity.BranchStock, error)
	// Stocked lists which branches have which variants of the products to sell now.
	Stocked(ctx context.Context, productIDs []string) ([]entity.VariantBranch, error)
	// HomeOf is the pin of a customer's main address; nil when there is none.
	HomeOf(ctx context.Context, customerID string) (lat, lng *float64, err error)
	Use(ctx context.Context, tx *gorm.DB, id string) (entity.BranchUse, error)

	// Shipping reads a branch's origin, own courier and pick-up; the couriers
	// offered belong to the company and are not in it.
	Shipping(ctx context.Context, id string) (entity.ShippingSettings, error)
	SaveShipping(ctx context.Context, id string, s entity.ShippingSettings) error
}
