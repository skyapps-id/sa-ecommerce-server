package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
)

type Category struct {
	ID           string `gorm:"primaryKey"`
	ParentID     *string
	Name         string
	Slug         string
	IsActive     bool
	SortOrder    int
	Translations CategoryTranslations `gorm:"type:jsonb"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (Category) TableName() string { return "categories" }

func (m *Category) ToEntity() *entity.Category {
	return &entity.Category{
		ID:           m.ID,
		ParentID:     m.ParentID,
		Name:         m.Name,
		Slug:         m.Slug,
		IsActive:     m.IsActive,
		SortOrder:    m.SortOrder,
		Translations: map[string]entity.CategoryTranslation(m.Translations),
		CreatedAt:    m.CreatedAt,
		UpdatedAt:    m.UpdatedAt,
	}
}

func ToCategoryModel(c *entity.Category) *Category {
	return &Category{
		ID:           c.ID,
		ParentID:     c.ParentID,
		Name:         c.Name,
		Slug:         c.Slug,
		IsActive:     c.IsActive,
		SortOrder:    c.SortOrder,
		Translations: CategoryTranslations(c.Translations),
	}
}
