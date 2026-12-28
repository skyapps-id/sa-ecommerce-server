package category

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Category, error) {
	var m model.Category
	if err := r.conn(ctx, tx).
		Where("id = ?", id).
		Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) FindBySlug(ctx context.Context, slug string) (*entity.Category, error) {
	var m model.Category
	if err := r.db.WithContext(ctx).
		Where("slug = ?", slug).
		Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}
