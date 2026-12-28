// Package region serves the administrative region list (RFC 0007).
package region

import (
	"context"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.RegionUsecase = (*Usecase)(nil)

type Usecase struct {
	regions repository.RegionRepository
}

func NewUsecase(regions repository.RegionRepository) *Usecase {
	return &Usecase{regions: regions}
}

func (u *Usecase) Children(ctx context.Context, code string) ([]entity.Region, error) {
	if code != "" {
		level := entity.RegionLevel(code)
		if level == 0 || level == entity.RegionVillage {
			return nil, errNotFound()
		}
		found, err := u.regions.FindMany(ctx, []string{code})
		if err != nil {
			return nil, internal(ctx, err)
		}
		if len(found) == 0 {
			return nil, errNotFound()
		}
	}
	out, err := u.regions.Children(ctx, code)
	if err != nil {
		return nil, internal(ctx, err)
	}
	return out, nil
}

func errNotFound() error {
	return apperror.New(apperror.RegionNotFound, "region not found")
}

func internal(ctx context.Context, err error) error {
	logger.ErrorCtx(ctx, "failed to load regions", "error", err)
	return apperror.New(apperror.InternalError, "failed to load regions")
}
