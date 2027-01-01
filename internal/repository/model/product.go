package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

type Product struct {
	ID           string `gorm:"primaryKey"`
	CategoryID   string
	Name         string
	Slug         string
	Description  string
	Status       string
	OptionNames  JSONStrings         `gorm:"type:jsonb"`
	Translations ProductTranslations `gorm:"type:jsonb"`
	ShopLinks    JSONStringMap       `gorm:"type:jsonb"`
	ShopOnly     bool
	CostMethod   string
	IsLotTracked bool
	MinStockQty  *decimal.Decimal
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (Product) TableName() string { return "products" }

func (m *Product) ToEntity() *entity.Product {
	return &entity.Product{
		ID:           m.ID,
		CategoryID:   m.CategoryID,
		Name:         m.Name,
		Slug:         m.Slug,
		Description:  m.Description,
		Status:       entity.ProductStatus(m.Status),
		OptionNames:  append([]string{}, m.OptionNames...),
		Translations: map[string]entity.ProductTranslation(m.Translations),
		ShopLinks:    map[string]string(m.ShopLinks),
		ShopOnly:     m.ShopOnly,
		CostMethod:   entity.CostMethod(m.CostMethod),
		IsLotTracked: m.IsLotTracked,
		MinStockQty:  m.MinStockQty,
		CreatedAt:    m.CreatedAt,
		UpdatedAt:    m.UpdatedAt,
	}
}

func ToProductModel(p *entity.Product) *Product {
	return &Product{
		ID:           p.ID,
		CategoryID:   p.CategoryID,
		Name:         p.Name,
		Slug:         p.Slug,
		Description:  p.Description,
		Status:       string(p.Status),
		OptionNames:  JSONStrings(p.OptionNames),
		Translations: ProductTranslations(p.Translations),
		ShopLinks:    JSONStringMap(p.ShopLinks),
		ShopOnly:     p.ShopOnly,
		CostMethod:   string(p.CostMethod),
		IsLotTracked: p.IsLotTracked,
		MinStockQty:  p.MinStockQty,
	}
}

type ProductVariant struct {
	ID             string `gorm:"primaryKey"`
	ProductID      string
	SKU            string `gorm:"column:sku"`
	Barcode        *string
	Options        JSONStringMap `gorm:"type:jsonb"`
	Price          decimal.Decimal
	CompareAtPrice *decimal.Decimal
	WeightGram     int
	UomID          string
	IsActive       bool
	SortOrder      int
	// LastPurchaseCost is kept by purchasing (RFC 0011): read only here.
	LastPurchaseCost *decimal.Decimal `gorm:"->"`
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (ProductVariant) TableName() string { return "product_variants" }

func (m *ProductVariant) ToEntity() entity.ProductVariant {
	return entity.ProductVariant{
		ID:               m.ID,
		ProductID:        m.ProductID,
		SKU:              m.SKU,
		Barcode:          text(m.Barcode),
		Options:          map[string]string(m.Options),
		Price:            m.Price,
		CompareAtPrice:   m.CompareAtPrice,
		WeightGram:       m.WeightGram,
		UnitID:           m.UomID,
		LastPurchaseCost: m.LastPurchaseCost,
		IsActive:         m.IsActive,
		SortOrder:        m.SortOrder,
		CreatedAt:        m.CreatedAt,
		UpdatedAt:        m.UpdatedAt,
	}
}

func ToProductVariantModel(v *entity.ProductVariant) *ProductVariant {
	return &ProductVariant{
		ID:             v.ID,
		ProductID:      v.ProductID,
		SKU:            v.SKU,
		Barcode:        OptionalText(v.Barcode),
		Options:        JSONStringMap(v.Options),
		Price:          v.Price,
		CompareAtPrice: v.CompareAtPrice,
		WeightGram:     v.WeightGram,
		UomID:          v.UnitID,
		IsActive:       v.IsActive,
		SortOrder:      v.SortOrder,
	}
}

type ProductImage struct {
	ID        string `gorm:"primaryKey"`
	ProductID string
	URL       string `gorm:"column:url"`
	Alt       string
	SortOrder int
	CreatedAt time.Time
}

func (ProductImage) TableName() string { return "product_images" }

func (m *ProductImage) ToEntity() entity.ProductImage {
	return entity.ProductImage{ID: m.ID, ProductID: m.ProductID, URL: m.URL, Alt: m.Alt, SortOrder: m.SortOrder}
}

// ProductSummaryRow is scanned from the list query, not a table.
type ProductSummaryRow struct {
	ID                   string
	Name                 string
	Slug                 string
	Status               string
	CategoryID           string
	CategoryName         string
	CategorySlug         string
	CategoryIsActive     bool
	Translations         ProductTranslations
	CategoryTranslations CategoryTranslations
	PriceMin             decimal.Decimal
	PriceMax             decimal.Decimal
	CompareAtPrice       *decimal.Decimal
	Available            int
	VariantCount         int
	ImageURL             *string
	ShopLinks            JSONStringMap
	ShopOnly             bool
	FlashEndsAt          *time.Time
	RatingRow
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (r *ProductSummaryRow) ToEntity() entity.ProductSummary {
	return entity.ProductSummary{
		ID:           r.ID,
		Name:         r.Name,
		Slug:         r.Slug,
		Translations: map[string]entity.ProductTranslation(r.Translations),
		Status:       entity.ProductStatus(r.Status),
		Category: entity.CategoryRef{
			ID: r.CategoryID, Name: r.CategoryName, Slug: r.CategorySlug, IsActive: r.CategoryIsActive,
			Translations: map[string]entity.CategoryTranslation(r.CategoryTranslations),
		},
		PriceMin:       r.PriceMin,
		PriceMax:       r.PriceMax,
		CompareAtPrice: r.CompareAtPrice,
		Available:      r.Available,
		VariantCount:   r.VariantCount,
		ImageURL:       r.ImageURL,
		ShopLinks:      map[string]string(r.ShopLinks),
		ShopOnly:       r.ShopOnly,
		FlashEndsAt:    r.FlashEndsAt,
		Rating:         r.RatingRow.ToEntity(),
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
	}
}

// OptionalText stores an empty string as NULL.
func OptionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
