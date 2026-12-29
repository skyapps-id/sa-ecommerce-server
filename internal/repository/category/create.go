package category

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, c *entity.Category) error {
	c.ID = utils.NewID()
	db := tx.WithContext(ctx)
	if err := db.Create(model.ToCategoryModel(c)).Error; err != nil {
		return err
	}
	return replaceSpecs(db, c.ID, c.Specs)
}
