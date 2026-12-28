// Package banner stores the home page banners (RFC 0008).
package banner

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.BannerRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) conn(ctx context.Context, tx []*gorm.DB) *gorm.DB {
	if len(tx) > 0 && tx[0] != nil {
		return tx[0].WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func toEntities(rows []model.Banner) []entity.Banner {
	out := make([]entity.Banner, len(rows))
	for i := range rows {
		out[i] = *rows[i].ToEntity()
	}
	return out
}

func (r *Repository) FindAll(ctx context.Context) ([]entity.Banner, error) {
	var rows []model.Banner
	if err := r.db.WithContext(ctx).
		Order("sort_order, created_at, id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return toEntities(rows), nil
}

func (r *Repository) FindLive(ctx context.Context, now time.Time, limit int) ([]entity.Banner, error) {
	var rows []model.Banner
	if err := r.db.WithContext(ctx).
		Where("is_active").
		Where("starts_at IS NULL OR starts_at <= ?", now).
		Where("ends_at IS NULL OR ends_at > ?", now).
		Order("sort_order, created_at, id").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return toEntities(rows), nil
}

func (r *Repository) FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Banner, error) {
	var m model.Banner
	if err := r.conn(ctx, tx).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) Count(ctx context.Context, tx *gorm.DB) (int64, error) {
	var n int64
	err := tx.WithContext(ctx).Model(&model.Banner{}).Count(&n).Error
	return n, err
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, b *entity.Banner) error {
	b.ID = utils.NewID()
	return tx.WithContext(ctx).Create(model.ToBannerModel(b)).Error
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, b *entity.Banner) error {
	return tx.WithContext(ctx).
		Model(&model.Banner{}).
		Where("id = ?", b.ID).
		Updates(map[string]any{
			"title":            b.Title,
			"image_url":        b.ImageURL,
			"mobile_image_url": b.MobileImageURL,
			"link_url":         b.LinkURL,
			"is_active":        b.IsActive,
			"sort_order":       b.SortOrder,
			"starts_at":        b.StartsAt,
			"ends_at":          b.EndsAt,
			"translations":     model.BannerTranslations(b.Translations),
			"updated_at":       clock.Now(),
		}).Error
}

func (r *Repository) SetSortOrder(ctx context.Context, tx *gorm.DB, id string, order int) error {
	return tx.WithContext(ctx).
		Model(&model.Banner{}).
		Where("id = ?", id).
		Updates(map[string]any{"sort_order": order, "updated_at": clock.Now()}).Error
}

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Where("id = ?", id).Delete(&model.Banner{}).Error
}
