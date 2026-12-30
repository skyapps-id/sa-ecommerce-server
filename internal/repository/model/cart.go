package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

type Cart struct {
	ID         string `gorm:"primaryKey"`
	TokenHash  *string
	CustomerID *string
	ExpiresAt  *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (Cart) TableName() string { return "carts" }

func (m *Cart) ToEntity() *entity.Cart {
	return &entity.Cart{ID: m.ID, TokenHash: m.TokenHash, CustomerID: m.CustomerID,
		ExpiresAt: m.ExpiresAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// CartLine is one row of the cart query: item (when any) plus catalog data.
type CartLine struct {
	ItemID         *string
	CartID         *string
	Quantity       *int
	ItemCreatedAt  *time.Time
	Note           string
	VariantID      string
	ProductID      string
	SKU            string `gorm:"column:sku"`
	Options        JSONStringMap
	Price          decimal.Decimal
	CompareAtPrice *decimal.Decimal
	WeightGram     int
	StockOnHand    int
	StockReserved  int
	VariantActive  bool
	ProductName    string
	ProductSlug    string
	ProductStatus  string
	OptionNames    JSONStrings
	Translations   ProductTranslations
	CategoryActive bool
	ImageURL       *string
	FlashOfferRow
}

func (m *CartLine) ToEntity() entity.CartLine {
	l := entity.CartLine{
		Variant: entity.ProductVariant{
			ID: m.VariantID, ProductID: m.ProductID, SKU: m.SKU, Options: map[string]string(m.Options),
			Price: m.Price, CompareAtPrice: m.CompareAtPrice, WeightGram: m.WeightGram,
			StockOnHand: m.StockOnHand, StockReserved: m.StockReserved, IsActive: m.VariantActive,
			Flash: m.FlashOfferRow.ToEntity(),
		},
		Product: entity.Product{
			ID: m.ProductID, Name: m.ProductName, Slug: m.ProductSlug,
			Status: entity.ProductStatus(m.ProductStatus), OptionNames: append([]string{}, m.OptionNames...),
			Translations: map[string]entity.ProductTranslation(m.Translations),
		},
		CategoryActive: m.CategoryActive,
		ImageURL:       m.ImageURL,
	}
	l.Item.VariantID = m.VariantID
	if m.ItemID != nil {
		l.Item.ID = *m.ItemID
		l.Item.CartID = deref(m.CartID)
		l.Item.Quantity = *m.Quantity
		l.Item.Note = m.Note
		l.Item.CreatedAt = *m.ItemCreatedAt
	}
	return l
}
