package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

type BannerUsecase interface {
	// List returns every banner, live or not, by sort order.
	List(ctx context.Context) ([]entity.Banner, error)
	// ListLive returns the banners shown now, at most MaxLive.
	ListLive(ctx context.Context) ([]entity.Banner, error)
	Get(ctx context.Context, id string) (*entity.Banner, error)
	// Create puts the banner last; SortOrder is ignored.
	Create(ctx context.Context, in entity.Banner) (*entity.Banner, error)
	// Update keeps the sort order; SortOrder is ignored.
	Update(ctx context.Context, in entity.Banner) (*entity.Banner, error)
	// Reorder takes every banner id, in the new order.
	Reorder(ctx context.Context, ids []string) ([]entity.Banner, error)
	Delete(ctx context.Context, id string) error
}
