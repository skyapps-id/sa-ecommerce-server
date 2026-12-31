package product

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) ProductsBySKU(ctx context.Context, tx *gorm.DB, skus []string) (map[string]string, error) {
	out := map[string]string{}
	if len(skus) == 0 {
		return out, nil
	}
	var rows []model.ProductVariant
	if err := tx.WithContext(ctx).Select("sku", "product_id").Where("sku IN ?", skus).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, v := range rows {
		out[v.SKU] = v.ProductID
	}
	return out, nil
}

func (r *Repository) IDBySlug(ctx context.Context, tx *gorm.DB, slug string) (string, error) {
	var ids []string
	err := tx.WithContext(ctx).Model(&model.Product{}).Where("slug = ?", slug).Limit(1).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return "", err
	}
	return ids[0], nil
}

func (r *Repository) UnitIDs(ctx context.Context) (map[string]string, error) {
	var rows []model.Unit
	if err := r.db.WithContext(ctx).Where("is_active").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, u := range rows {
		out[strings.ToUpper(u.Code)] = u.ID
	}
	return out, nil
}
