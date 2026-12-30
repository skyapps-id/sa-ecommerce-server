package model

import "sa-ecommerce/server/internal/entity"

type SpecTranslations = JSONObject[entity.SpecText]

type ProductSpec struct {
	ProductID    string `gorm:"primaryKey"`
	SortOrder    int    `gorm:"primaryKey;autoIncrement:false"`
	Name         string
	Value        string
	Translations SpecTranslations `gorm:"type:jsonb"`
	IsHighlight  bool
}

func (ProductSpec) TableName() string { return "product_specs" }

func (m ProductSpec) ToEntity() entity.Spec {
	return entity.Spec{Name: m.Name, Value: m.Value, Translations: m.Translations, IsHighlight: m.IsHighlight}
}

type CategorySpec struct {
	CategoryID   string `gorm:"primaryKey"`
	SortOrder    int    `gorm:"primaryKey;autoIncrement:false"`
	Name         string
	Translations SpecTranslations `gorm:"type:jsonb"`
	IsHighlight  bool
}

func (CategorySpec) TableName() string { return "category_specs" }

func (m CategorySpec) ToEntity() entity.Spec {
	return entity.Spec{Name: m.Name, Translations: m.Translations, IsHighlight: m.IsHighlight}
}
