package product

import (
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

func findSpecs(db *gorm.DB, productID string) ([]entity.Spec, error) {
	var rows []model.ProductSpec
	if err := db.Where("product_id = ?", productID).Order("sort_order").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.Spec, len(rows))
	for i, r := range rows {
		out[i] = r.ToEntity()
	}
	return out, nil
}

func replaceSpecs(db *gorm.DB, productID string, specs []entity.Spec) error {
	if err := db.Where("product_id = ?", productID).Delete(&model.ProductSpec{}).Error; err != nil {
		return err
	}
	if len(specs) == 0 {
		return nil
	}
	rows := make([]model.ProductSpec, len(specs))
	for i, s := range specs {
		rows[i] = model.ProductSpec{ProductID: productID, SortOrder: i, Name: s.Name, Value: s.Value, Translations: s.Translations, IsHighlight: s.IsHighlight}
	}
	return db.Create(&rows).Error
}
