package repository

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

type RegionRepository interface {
	// Children lists the regions under parentCode ("" for provinces), by name.
	Children(ctx context.Context, parentCode string) ([]entity.Region, error)
	// FindMany returns the regions that exist among codes, in any order.
	FindMany(ctx context.Context, codes []string) ([]entity.Region, error)
}
