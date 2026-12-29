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
	}
}

type ProductVariant struct {
	ID             string `gorm:"primaryKey"`
	ProductID      string
	SKU            string        `gorm:"column:sku"`
	Options        JSONStringMap `gorm:"type:jsonb"`
	Price          decimal.Decimal
	CompareAtPrice *decimal.Decimal
	WeightGram     int
	StockOnHand    int
	StockReserved  int
	IsActive       bool
	SortOrder      int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (ProductVariant) TableName() string { return "product_variants" }

func (m *ProductVariant) ToEntity() entity.ProductVariant {
	return entity.ProductVariant{
		ID:             m.ID,
		ProductID:      m.ProductID,
		SKU:            m.SKU,
		Options:        map[string]string(m.Options),
		Price:          m.Price,
		CompareAtPrice: m.CompareAtPrice,
		WeightGram:     m.WeightGram,
		StockOnHand:    m.StockOnHand,
		StockReserved:  m.StockReserved,
		IsActive:       m.IsActive,
		SortOrder:      m.SortOrder,
		CreatedAt:      m.CreatedAt,
		UpdatedAt:      m.UpdatedAt,
	}
}

func ToProductVariantModel(v *entity.ProductVariant) *ProductVariant {
	return &ProductVariant{
		ID:             v.ID,
		ProductID:      v.ProductID,
		SKU:            v.SKU,
		Options:        JSONStringMap(v.Options),
		Price:          v.Price,
		CompareAtPrice: v.CompareAtPrice,
		WeightGram:     v.WeightGram,
		StockOnHand:    v.StockOnHand,
		StockReserved:  v.StockReserved,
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

type StockMovement struct {
	ID            string `gorm:"primaryKey"`
	VariantID     string
	DeltaOnHand   int
	DeltaReserved int
	Reason        string
	RefType       *string
	RefID         *string
	Note          string
	CreatedAt     time.Time
}

func (StockMovement) TableName() string { return "stock_movements" }

func (m *StockMovement) ToEntity() entity.StockMovement {
	return entity.StockMovement{
		ID:            m.ID,
		VariantID:     m.VariantID,
		DeltaOnHand:   m.DeltaOnHand,
		DeltaReserved: m.DeltaReserved,
		Reason:        m.Reason,
		RefType:       m.RefType,
		RefID:         m.RefID,
		Note:          m.Note,
		CreatedAt:     m.CreatedAt,
	}
}

func ToStockMovementModel(s *entity.StockMovement) *StockMovement {
	return &StockMovement{
		ID:            s.ID,
		VariantID:     s.VariantID,
		DeltaOnHand:   s.DeltaOnHand,
		DeltaReserved: s.DeltaReserved,
		Reason:        s.Reason,
		RefType:       s.RefType,
		RefID:         s.RefID,
		Note:          s.Note,
	}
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
	FlashEndsAt          *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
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
		FlashEndsAt:    r.FlashEndsAt,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
	}
}
