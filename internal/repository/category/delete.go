package category

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).
		Where("id = ?", id).
		Delete(&model.Category{}).Error
}
