package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// StoreUsecase holds the store's identity and SEO settings (RFC 0013).
type StoreUsecase interface {
	Profile(ctx context.Context) (*entity.StoreProfile, error)
	SaveProfile(ctx context.Context, in entity.StoreProfile) (*entity.StoreProfile, error)
	SEO(ctx context.Context) (*entity.StoreSEO, error)
	SaveSEO(ctx context.Context, in entity.StoreSEO) (*entity.StoreSEO, error)
}
