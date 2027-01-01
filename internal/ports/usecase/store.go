package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// OrderGate says whether the website takes new orders (RFC 0013).
type OrderGate interface {
	// TakesOrders fails with CATALOG_MODE while it does not.
	TakesOrders(ctx context.Context) error
}

// StoreUsecase holds the store's identity, SEO and storefront settings (RFC 0013).
type StoreUsecase interface {
	OrderGate
	Storefront(ctx context.Context) (*entity.StorefrontSettings, error)
	SaveStorefront(ctx context.Context, in entity.StorefrontSettings) (*entity.StorefrontSettings, error)
	Profile(ctx context.Context) (*entity.StoreProfile, error)
	SaveProfile(ctx context.Context, in entity.StoreProfile) (*entity.StoreProfile, error)
	SEO(ctx context.Context) (*entity.StoreSEO, error)
	SaveSEO(ctx context.Context, in entity.StoreSEO) (*entity.StoreSEO, error)
}
