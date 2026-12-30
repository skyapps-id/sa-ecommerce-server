package category

import (
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

// attachSpecs sets the specification rows of each category, in one query.
func attachSpecs(db *gorm.DB, categories []entity.Category) error {
	if len(categories) == 0 {
		return nil
	}
	ids := make([]string, len(categories))
	at := make(map[string]int, len(categories))
	for i, c := range categories {
		ids[i], at[c.ID] = c.ID, i
	}
	var rows []model.CategorySpec
	if err := db.Where("category_id IN ?", ids).Order("category_id, sort_order").Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		c := &categories[at[r.CategoryID]]
		c.Specs = append(c.Specs, r.ToEntity())
	}
	return nil
}

func replaceSpecs(db *gorm.DB, categoryID string, specs []entity.Spec) error {
	if err := db.Where("category_id = ?", categoryID).Delete(&model.CategorySpec{}).Error; err != nil {
		return err
	}
	if len(specs) == 0 {
		return nil
	}
	rows := make([]model.CategorySpec, len(specs))
	for i, s := range specs {
		rows[i] = model.CategorySpec{CategoryID: categoryID, SortOrder: i, Name: s.Name, Translations: s.Translations, IsHighlight: s.IsHighlight}
	}
	return db.Create(&rows).Error
}
