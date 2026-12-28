package model

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"sa-ecommerce/server/internal/entity"
)

type Banner struct {
	ID             string `gorm:"primaryKey"`
	Title          string
	ImageURL       string
	MobileImageURL *string
	LinkURL        *string
	IsActive       bool
	SortOrder      int
	StartsAt       *time.Time
	EndsAt         *time.Time
	Translations   BannerTranslations `gorm:"type:jsonb"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Banner) TableName() string { return "banners" }

// BannerTranslations stores translations in a jsonb column; nil is written as {}.
type BannerTranslations map[string]entity.BannerTranslation

func (t BannerTranslations) Value() (driver.Value, error) {
	if t == nil {
		return "{}", nil
	}
	b, err := json.Marshal(map[string]entity.BannerTranslation(t))
	return string(b), err
}

func (t *BannerTranslations) Scan(src any) error {
	return scanJSON(src, t)
}

func (m *Banner) ToEntity() *entity.Banner {
	return &entity.Banner{
		ID:             m.ID,
		Title:          m.Title,
		ImageURL:       m.ImageURL,
		MobileImageURL: m.MobileImageURL,
		LinkURL:        m.LinkURL,
		IsActive:       m.IsActive,
		SortOrder:      m.SortOrder,
		StartsAt:       m.StartsAt,
		EndsAt:         m.EndsAt,
		Translations:   map[string]entity.BannerTranslation(m.Translations),
		CreatedAt:      m.CreatedAt,
		UpdatedAt:      m.UpdatedAt,
	}
}

func ToBannerModel(b *entity.Banner) *Banner {
	return &Banner{
		ID:             b.ID,
		Title:          b.Title,
		ImageURL:       b.ImageURL,
		MobileImageURL: b.MobileImageURL,
		LinkURL:        b.LinkURL,
		IsActive:       b.IsActive,
		SortOrder:      b.SortOrder,
		StartsAt:       b.StartsAt,
		EndsAt:         b.EndsAt,
		Translations:   BannerTranslations(b.Translations),
	}
}
