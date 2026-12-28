package category

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/repository/model"
)

// SlugTaken reports whether another category uses slug in any language.
func (r *Repository) SlugTaken(ctx context.Context, tx *gorm.DB, slug, exceptID string) (bool, error) {
	cond, args := model.AnySlug("", slug)
	query := tx.WithContext(ctx).
		Model(&model.Category{}).
		Where(cond, args...)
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
