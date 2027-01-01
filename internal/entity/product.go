package entity

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type ProductStatus string

const (
	ProductDraft    ProductStatus = "draft"
	ProductActive   ProductStatus = "active"
	ProductArchived ProductStatus = "archived"
)

func (s ProductStatus) Valid() bool {
	return s == ProductDraft || s == ProductActive || s == ProductArchived
}

// LowStockThreshold is where the storefront starts saying "sisa sedikit".
const LowStockThreshold = 5

// Product is shown in the storefront only when it is active, has an active
// variant and its category is active (RFC 0004 §1).
type Product struct {
	ID          string
	CategoryID  string
	Category    *CategoryRef
	Name        string
	Slug        string
	Description string
	Status      ProductStatus
	// OptionNames such as ["Ukuran","Warna"]; empty for a single default variant.
	OptionNames []string
	Variants    []ProductVariant
	Images      []ProductImage
	Specs       []Spec
	// ShopLinks are its pages in other online shops, by Shops code.
	ShopLinks map[string]string
	// ShopOnly: sold only in those shops. The website shows it but takes no
	// orders for it.
	ShopOnly bool
	// Translations by language other than the default (RFC 0005).
	Translations map[string]ProductTranslation
	// Stock settings (RFC 0010): cost method and lot tracking lock once the
	// product has stock movements; MinStockQty overrides LowStockThreshold.
	CostMethod   CostMethod
	IsLotTracked bool
	MinStockQty  *decimal.Decimal
	// Rating is read only; nil without visible reviews (RFC 0016).
	Rating *RatingSummary
	// HasMovements is read only: whether the locked settings may still change.
	HasMovements bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type CategoryRef struct {
	ID           string
	Name         string
	Slug         string
	IsActive     bool
	Translations map[string]CategoryTranslation
}

// ProductVariant carries price (rupiah, see pkg/money), weight and stock. Options keys equal
// the product's OptionNames.
type ProductVariant struct {
	ID        string
	ProductID string
	SKU       string
	// Barcode is the manufacturer's code (see pkg/barcode); empty without one.
	Barcode        string
	Options        map[string]string
	Price          decimal.Decimal
	CompareAtPrice *decimal.Decimal
	WeightGram     int
	// UnitID is the base unit stock is counted in (PCS unless set).
	UnitID   string
	UnitCode string
	// Units are other units with their factor, for stock documents and purchases.
	Units []VariantUnit
	// StockOnHand and StockReserved are read only: the online warehouse,
	// without expired batches (RFC 0010 §8), in whole base units.
	StockOnHand   int
	StockReserved int
	// LastPurchaseCost is the last purchase price per base unit before VAT (RFC 0011).
	LastPurchaseCost *decimal.Decimal
	IsActive         bool
	SortOrder        int
	// InitialStock is input only: the stock a new variant starts with, posted
	// as an opening adjustment at InitialCost per base unit.
	InitialStock int
	InitialCost  *decimal.Decimal
	// Flash is the live flash sale offer, when the read includes it (RFC 0009).
	Flash     *FlashOffer
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (v ProductVariant) Available() int { return v.StockOnHand - v.StockReserved }

// SellingPrice is the flash price while an offer is live, else the price.
func (v ProductVariant) SellingPrice() decimal.Decimal {
	if v.Flash != nil {
		return v.Flash.Price
	}
	return v.Price
}

// Label joins option values in the product's option order: "M / Merah".
func (v ProductVariant) Label(optionNames []string) string {
	parts := make([]string, 0, len(optionNames))
	for _, name := range optionNames {
		parts = append(parts, v.Options[name])
	}
	return strings.Join(parts, " / ")
}

type ProductImage struct {
	ID        string
	ProductID string
	URL       string
	Alt       string
	SortOrder int
}

type ProductSort string

const (
	SortNewest    ProductSort = "newest"
	SortPriceAsc  ProductSort = "price_asc"
	SortPriceDesc ProductSort = "price_desc"
	// SortDiscount puts the biggest percentage off first.
	SortDiscount ProductSort = "discount"
)

type ProductFilter struct {
	Search string
	// CategoryID includes products of its sub-categories.
	CategoryID string
	// Statuses keeps products in any of these; empty keeps all.
	Statuses []ProductStatus
	// PublicOnly keeps products the storefront may show.
	PublicOnly bool
	// OnSale keeps products whose cheapest active variant has a compare-at price above its price.
	OnSale bool
	// Place keeps products a branch called this (Branch.Place) has to sell now.
	Place string
	Sort  ProductSort
	Page  int
	Limit int
}

// ProductSummary is one row of a product list; prices come from active variants.
type ProductSummary struct {
	ID           string
	Name         string
	Slug         string
	Translations map[string]ProductTranslation
	Status       ProductStatus
	Category     CategoryRef
	PriceMin     decimal.Decimal
	PriceMax     decimal.Decimal
	// CompareAtPrice belongs to the cheapest active variant.
	CompareAtPrice *decimal.Decimal
	Available      int
	VariantCount   int
	ImageURL       *string
	ShopLinks      map[string]string
	ShopOnly       bool
	// FlashEndsAt is set when an active variant has a live flash price; prices
	// above already count it (RFC 0009 §2).
	FlashEndsAt *time.Time
	// Rating is nil without visible reviews.
	Rating    *RatingSummary
	CreatedAt time.Time
	UpdatedAt time.Time
}

// RelatedElsewhere is the distance of a product from an unrelated category.
const RelatedElsewhere = 2

// RelatedProduct is a candidate to show beside another product.
type RelatedProduct struct {
	ProductSummary
	// Distance is 0 in the same category, 1 in another one under the same top
	// category, RelatedElsewhere otherwise.
	Distance int
}

type ProductListResult struct {
	Items   []ProductSummary
	HasMore bool
}
