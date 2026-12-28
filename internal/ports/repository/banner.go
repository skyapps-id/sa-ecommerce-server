package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

type BannerRepository interface {
	// FindAll lists every banner by sort order.
	FindAll(ctx context.Context) ([]entity.Banner, error)
	// FindLive lists at most limit banners shown at now, by sort order.
	FindLive(ctx context.Context, now time.Time, limit int) ([]entity.Banner, error)
	FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Banner, error)
	Count(ctx context.Context, tx *gorm.DB) (int64, error)
	// Create assigns b.ID (UUIDv7).
	Create(ctx context.Context, tx *gorm.DB, b *entity.Banner) error
	Update(ctx context.Context, tx *gorm.DB, b *entity.Banner) error
	SetSortOrder(ctx context.Context, tx *gorm.DB, id string, order int) error
	Delete(ctx context.Context, tx *gorm.DB, id string) error
}
