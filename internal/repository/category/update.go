package category

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, c *entity.Category) error {
	db := tx.WithContext(ctx)
	if err := db.
		Model(&model.Category{}).
		Where("id = ?", c.ID).
		Updates(map[string]any{
			"parent_id":    c.ParentID,
			"name":         c.Name,
			"slug":         c.Slug,
			"is_active":    c.IsActive,
			"sort_order":   c.SortOrder,
			"translations": model.CategoryTranslations(c.Translations),
			"updated_at":   clock.Now(),
		}).Error; err != nil {
		return err
	}
	return replaceSpecs(db, c.ID, c.Specs)
}
