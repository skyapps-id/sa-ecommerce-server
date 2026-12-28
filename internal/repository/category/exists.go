package category

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) SlugTaken(ctx context.Context, tx *gorm.DB, slug, exceptID string) (bool, error) {
	query := tx.WithContext(ctx).
		Model(&model.Category{}).
		Where("slug = ?", slug)
	if exceptID != "" {
		query = query.Where("id <> ?", exceptID)
	}
	var n int64
	if err := query.Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

func (r *Repository) HasChildren(ctx context.Context, tx *gorm.DB, id string) (bool, error) {
	var n int64
	if err := tx.WithContext(ctx).
		Model(&model.Category{}).
		Where("parent_id = ?", id).
		Limit(1).
		Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}
