package model

import "sa-ecommerce/server/internal/entity"

type Region struct {
	Code       string `gorm:"primaryKey"`
	ParentCode *string
	Level      int
	Name       string
	PostalCode *string
	Latitude   *float64
	Longitude  *float64
}

func (Region) TableName() string { return "regions" }

func (m *Region) ToEntity() entity.Region {
	return entity.Region{Code: m.Code, ParentCode: deref(m.ParentCode), Level: m.Level, Name: m.Name,
		PostalCode: deref(m.PostalCode), Latitude: m.Latitude, Longitude: m.Longitude}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
