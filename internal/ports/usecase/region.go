package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

type RegionUsecase interface {
	// Children lists the regions one level under code ("" for provinces);
	// REGION_NOT_FOUND when code does not exist.
	Children(ctx context.Context, code string) ([]entity.Region, error)
}
