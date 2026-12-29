package category

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Category, error) {
	db := r.conn(ctx, tx)
	var m model.Category
	if err := db.
		Where("id = ?", id).
		Take(&m).Error; err != nil {
		return nil, err
	}
	out := []entity.Category{*m.ToEntity()}
	if err := attachSpecs(db, out); err != nil {
		return nil, err
	}
	return &out[0], nil
}

// FindBySlug matches the slug in any language.
func (r *Repository) FindBySlug(ctx context.Context, slug string) (*entity.Category, error) {
	var m model.Category
	cond, args := model.AnySlug("", slug)
	if err := r.db.WithContext(ctx).
		Where(cond, args...).
		Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}
