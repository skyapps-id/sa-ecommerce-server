package model

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
)

// Requests

type ProductRequest struct {
	CategoryID string `json:"category_id" validate:"required,uuid"`
	Name       string `json:"name" validate:"required,max=150"`
	// Slug is generated from the name when empty.
	Slug        string `json:"slug" validate:"omitempty,max=160"`
	Description string `json:"description" validate:"max=5000"`
	// Status defaults to draft.
	Status string `json:"status" validate:"omitempty,oneof=draft active archived" enums:"draft,active,archived"`
	// OptionNames such as ["Ukuran","Warna"]; empty for a product with one variant.
	OptionNames []string                `json:"option_names" validate:"max=3"`
	Variants    []ProductVariantRequest `json:"variants" validate:"required,min=1,max=100,dive"`
	Images      []ProductImageRequest   `json:"images" validate:"max=10,dive"`
	// Specs are shown in this order, at most 50; names must differ.
	Specs []ProductSpecRequest `json:"specs"`
	// ShopLinks are its pages in other online shops, by shop (shopee); an empty
	// link is dropped.
	ShopLinks map[string]string `json:"shop_links"`
	// ShopOnly sells it only in those shops: the website shows it without a
	// cart. Needs a link.
	ShopOnly bool `json:"shop_only"`
	// Translations by language other than id, e.g. {"en": {...}}; an empty
	// translation is dropped.
	Translations map[string]ProductTranslationRequest `json:"translations"`
	// CostMethod defaults to average; it and IsLotTracked lock once stock has moved.
	CostMethod   string `json:"cost_method" validate:"omitempty,oneof=average fifo" enums:"average,fifo"`
	IsLotTracked bool   `json:"is_lot_tracked"`
	// MinStockQty is where the stock counts as low; null uses 5.
	MinStockQty *string `json:"min_stock_qty" example:"10"`
}

type ProductTranslationRequest struct {
	Name string `json:"name" validate:"max=150"`
	// Slug is generated from the name when empty.
	Slug        string `json:"slug" validate:"max=160"`
	Description string `json:"description" validate:"max=5000"`
	// OptionNames translate option_names by position; empty keeps them.
	OptionNames []string `json:"option_names" validate:"max=3"`
}

type ProductTranslationResponse struct {
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Description string   `json:"description"`
	OptionNames []string `json:"option_names"`
}

func productTranslations(m map[string]entity.ProductTranslation) map[string]ProductTranslationResponse {
	out := make(map[string]ProductTranslationResponse, len(m))
	for loc, t := range m {
		out[loc] = ProductTranslationResponse{
			Name: t.Name, Slug: t.Slug, Description: t.Description, OptionNames: optionNames(t.OptionNames),
		}
	}
	return out
}

type ProductVariantRequest struct {
	// ID of an existing variant to update; empty creates a variant.
	ID  string `json:"id" validate:"omitempty,uuid"`
	SKU string `json:"sku" validate:"required,max=64"`
	// Barcode is the manufacturer's code, 8, 12, 13 or 14 digits; empty without one.
	Barcode string `json:"barcode" validate:"max=14" example:"8991234567890"`
	// Options maps every option name to a value, e.g. {"Ukuran":"M"}.
	Options map[string]string `json:"options"`
	// Price in rupiah as a decimal string, e.g. "75000".
	Price string `json:"price" validate:"required" example:"75000"`
	// CompareAtPrice is the struck-through price; null or greater than price.
	CompareAtPrice *string `json:"compare_at_price" example:"99000"`
	WeightGram     int     `json:"weight_gram" validate:"required,min=1"`
	// IsActive defaults to true.
	IsActive *bool `json:"is_active"`
	// InitialStock applies to new variants only, posted as an opening
	// adjustment in the online warehouse; use stock adjustments later.
	InitialStock int `json:"initial_stock" validate:"min=0"`
	// InitialCost per base unit for InitialStock; empty means 0.
	InitialCost *string `json:"initial_cost" example:"45000"`
	// UnitID is the base unit stock is counted in; empty keeps it (PCS for a new variant).
	UnitID string `json:"unit_id" validate:"omitempty,uuid"`
	// Units are other units for stock documents and purchases, e.g. DUS = 12.
	Units []VariantUnitRequest `json:"units" validate:"max=5,dive"`
}

type VariantUnitRequest struct {
	UnitID string `json:"unit_id" validate:"required,uuid"`
	// Factor is how many base units one holds, a decimal string above 1.
	Factor string `json:"factor" validate:"required" example:"12"`
}

type VariantUnitResponse struct {
	UnitID       string `json:"unit_id"`
	UnitCode     string `json:"unit_code"`
	UnitName     string `json:"unit_name"`
	AllowDecimal bool   `json:"allow_decimal"`
	Factor       string `json:"factor" example:"12"`
}

type ProductImageRequest struct {
	URL string `json:"url" validate:"required,max=1000"`
	Alt string `json:"alt" validate:"max=150"`
}

// ToEntity parses decimal strings; a bad one fails with VALIDATION_FAILED
// keyed like variants[0].price.
func (r ProductRequest) ToEntity(id string) (entity.Product, error) {
	var dec DecimalFields
	p := entity.Product{
		ID:           id,
		CategoryID:   r.CategoryID,
		Name:         r.Name,
		Slug:         r.Slug,
		Description:  r.Description,
		Status:       entity.ProductStatus(r.Status),
		OptionNames:  r.OptionNames,
		CostMethod:   entity.CostMethod(r.CostMethod),
		IsLotTracked: r.IsLotTracked,
		MinStockQty:  dec.Optional("min_stock_qty", r.MinStockQty),
		Variants:     make([]entity.ProductVariant, len(r.Variants)),
		Images:       make([]entity.ProductImage, len(r.Images)),
		Specs:        productSpecs(r.Specs),
		ShopLinks:    r.ShopLinks,
		ShopOnly:     r.ShopOnly,
	}
	if len(r.Translations) > 0 {
		p.Translations = make(map[string]entity.ProductTranslation, len(r.Translations))
		for loc, t := range r.Translations {
			p.Translations[loc] = entity.ProductTranslation{
				Name: t.Name, Slug: t.Slug, Description: t.Description, OptionNames: t.OptionNames,
			}
		}
	}
	for i, v := range r.Variants {
		active := true
		if v.IsActive != nil {
			active = *v.IsActive
		}
		field := fmt.Sprintf("variants[%d].", i)
		p.Variants[i] = entity.ProductVariant{
			ID: v.ID, SKU: v.SKU, Barcode: v.Barcode, Options: v.Options,
			Price:          dec.Parse(field+"price", v.Price),
			CompareAtPrice: dec.Optional(field+"compare_at_price", v.CompareAtPrice),
			WeightGram:     v.WeightGram, IsActive: active, InitialStock: v.InitialStock,
			InitialCost: dec.Optional(field+"initial_cost", v.InitialCost),
			UnitID:      v.UnitID,
			Units:       make([]entity.VariantUnit, len(v.Units)),
		}
		for j, u := range v.Units {
			p.Variants[i].Units[j] = entity.VariantUnit{UnitID: u.UnitID,
				Factor: dec.Parse(fmt.Sprintf("%sunits[%d].factor", field, j), u.Factor)}
		}
	}
	for i, img := range r.Images {
		p.Images[i] = entity.ProductImage{URL: img.URL, Alt: img.Alt}
	}
	return p, dec.Err()
}

// Shared responses

type CategoryRefResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type ProductImageResponse struct {
	URL string `json:"url"`
	Alt string `json:"alt"`
}

func toCategoryRef(c *entity.CategoryRef) CategoryRefResponse {
	if c == nil {
		return CategoryRefResponse{}
	}
	return CategoryRefResponse{ID: c.ID, Name: c.Name, Slug: c.Slug}
}

func toImages(images []entity.ProductImage) []ProductImageResponse {
	out := make([]ProductImageResponse, len(images))
	for i, img := range images {
		out[i] = ProductImageResponse{URL: img.URL, Alt: img.Alt}
	}
	return out
}

func optionNames(names []string) []string {
	if names == nil {
		return []string{}
	}
	return names
}

func options(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// Admin responses

type ProductResponse struct {
	ID          string                   `json:"id"`
	CategoryID  string                   `json:"category_id"`
	Category    CategoryRefResponse      `json:"category"`
	Name        string                   `json:"name"`
	Slug        string                   `json:"slug"`
	Description string                   `json:"description"`
	Status      string                   `json:"status" enums:"draft,active,archived"`
	OptionNames []string                 `json:"option_names"`
	Variants    []ProductVariantResponse `json:"variants"`
	Images      []ProductImageResponse   `json:"images"`
	Specs       []ProductSpecResponse    `json:"specs"`
	// ShopLinks by shop (shopee).
	ShopLinks map[string]string `json:"shop_links"`
	// ShopOnly: sold only in those shops, not on the website.
	ShopOnly bool `json:"shop_only"`
	// Translations always has an object; missing languages fall back to id.
	Translations map[string]ProductTranslationResponse `json:"translations"`
	CostMethod   string                                `json:"cost_method" enums:"average,fifo"`
	IsLotTracked bool                                  `json:"is_lot_tracked"`
	MinStockQty  *string                               `json:"min_stock_qty"`
	// HasMovements: stock has moved, so cost_method, is_lot_tracked and unit_id are locked.
	HasMovements bool   `json:"has_movements"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

type ProductVariantResponse struct {
	ID  string `json:"id"`
	SKU string `json:"sku"`
	// Barcode is empty without one.
	Barcode        string                `json:"barcode"`
	Options        map[string]string     `json:"options"`
	Label          string                `json:"label"`
	Price          string                `json:"price" example:"75000"`
	CompareAtPrice *string               `json:"compare_at_price" example:"99000"`
	WeightGram     int                   `json:"weight_gram"`
	UnitID         string                `json:"unit_id"`
	UnitCode       string                `json:"unit_code" example:"PCS"`
	Units          []VariantUnitResponse `json:"units"`
	// StockOnHand, StockReserved and Available are the online warehouse, in whole base units.
	StockOnHand   int `json:"stock_on_hand"`
	StockReserved int `json:"stock_reserved"`
	Available     int `json:"available"`
	// LastPurchaseCost is the last purchase price per base unit before VAT (RFC 0011); null before any purchase.
	LastPurchaseCost *string `json:"last_purchase_cost"`
	IsActive         bool    `json:"is_active"`
}

func ToProductResponse(p *entity.Product) ProductResponse {
	out := ProductResponse{
		ID:           p.ID,
		CategoryID:   p.CategoryID,
		Category:     toCategoryRef(p.Category),
		Name:         p.Name,
		Slug:         p.Slug,
		Description:  p.Description,
		Status:       string(p.Status),
		OptionNames:  optionNames(p.OptionNames),
		Variants:     make([]ProductVariantResponse, len(p.Variants)),
		Images:       toImages(p.Images),
		Specs:        toProductSpecs(p.Specs),
		ShopLinks:    options(p.ShopLinks),
		ShopOnly:     p.ShopOnly,
		Translations: productTranslations(p.Translations),
		CostMethod:   string(p.CostMethod),
		IsLotTracked: p.IsLotTracked,
		MinStockQty:  qtyPtr(p.MinStockQty),
		HasMovements: p.HasMovements,
		CreatedAt:    p.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:    p.UpdatedAt.UTC().Format(time.RFC3339),
	}
	for i := range p.Variants {
		out.Variants[i] = ToProductVariantResponse(&p.Variants[i], p.OptionNames)
	}
	return out
}

func qtyPtr(d *decimal.Decimal) *string {
	if d == nil {
		return nil
	}
	s := qty(*d)
	return &s
}

func ToProductVariantResponse(v *entity.ProductVariant, names []string) ProductVariantResponse {
	units := make([]VariantUnitResponse, len(v.Units))
	for i, u := range v.Units {
		units[i] = VariantUnitResponse{UnitID: u.UnitID, UnitCode: u.UnitCode, UnitName: u.UnitName,
			AllowDecimal: u.AllowDecimal, Factor: u.Factor.String()}
	}
	return ProductVariantResponse{
		UnitID:           v.UnitID,
		UnitCode:         v.UnitCode,
		Units:            units,
		ID:               v.ID,
		SKU:              v.SKU,
		Barcode:          v.Barcode,
		Options:          options(v.Options),
		Label:            v.Label(names),
		Price:            money.String(v.Price),
		CompareAtPrice:   money.StringPtr(v.CompareAtPrice),
		WeightGram:       v.WeightGram,
		StockOnHand:      v.StockOnHand,
		StockReserved:    v.StockReserved,
		Available:        v.Available(),
		LastPurchaseCost: costPtr(v.LastPurchaseCost),
		IsActive:         v.IsActive,
	}
}

type ProductSummaryResponse struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Slug           string              `json:"slug"`
	Status         string              `json:"status" enums:"draft,active,archived"`
	Category       CategoryRefResponse `json:"category"`
	PriceMin       string              `json:"price_min" example:"75000"`
	PriceMax       string              `json:"price_max" example:"85000"`
	CompareAtPrice *string             `json:"compare_at_price" example:"99000"`
	Available      int                 `json:"available"`
	VariantCount   int                 `json:"variant_count"`
	ImageURL       *string             `json:"image_url"`
	// Shops are the online shops it has a link to.
	Shops []string `json:"shops" example:"shopee"`
	// ShopOnly: sold only in those shops, not on the website.
	ShopOnly  bool   `json:"shop_only"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type ProductListResponse struct {
	List       []ProductSummaryResponse       `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToProductListResponse(r *entity.ProductListResult, page, limit int) ProductListResponse {
	out := ProductListResponse{
		List:       make([]ProductSummaryResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore),
	}
	for i, s := range r.Items {
		out.List[i] = ProductSummaryResponse{
			ID:             s.ID,
			Name:           s.Name,
			Slug:           s.Slug,
			Status:         string(s.Status),
			Category:       toCategoryRef(&s.Category),
			PriceMin:       money.String(s.PriceMin),
			PriceMax:       money.String(s.PriceMax),
			CompareAtPrice: money.StringPtr(s.CompareAtPrice),
			Available:      s.Available,
			VariantCount:   s.VariantCount,
			ImageURL:       s.ImageURL,
			Shops:          shopCodes(s.ShopLinks),
			ShopOnly:       s.ShopOnly,
			CreatedAt:      s.CreatedAt.UTC().Format(time.RFC3339),
			UpdatedAt:      s.UpdatedAt.UTC().Format(time.RFC3339),
		}
	}
	return out
}

// Storefront responses: no stock counts, only whether a variant can be bought.

type PublicProductResponse struct {
	ID       string              `json:"id"`
	Category CategoryRefResponse `json:"category"`
	Name     string              `json:"name"`
	Slug     string              `json:"slug"`
	// Slugs maps every language to the slug, for language links and hreflang.
	Slugs       map[string]string              `json:"slugs"`
	Description string                         `json:"description"`
	OptionNames []string                       `json:"option_names"`
	Variants    []PublicProductVariantResponse `json:"variants"`
	Images      []ProductImageResponse         `json:"images"`
	Specs       []SpecResponse                 `json:"specs"`
	// ShopLinks are its pages in other online shops; empty while the store hides them.
	ShopLinks []ShopLinkResponse `json:"shop_links"`
	// ShopOnly: sold only in other online shops; the website takes no orders for it.
	ShopOnly bool `json:"shop_only"`
	// Rating is null while the store has reviews switched off.
	Rating    *ProductRatingResponse `json:"rating"`
	UpdatedAt string                 `json:"updated_at"`
}

type PublicProductVariantResponse struct {
	ID             string            `json:"id"`
	SKU            string            `json:"sku"`
	Options        map[string]string `json:"options"`
	Label          string            `json:"label"`
	Price          string            `json:"price" example:"75000"`
	CompareAtPrice *string           `json:"compare_at_price" example:"99000"`
	WeightGram     int               `json:"weight_gram"`
	InStock        bool              `json:"in_stock"`
	// LowStock means only a few are left ("sisa sedikit").
	LowStock bool `json:"low_stock"`
	// Places are the cities it ships from, the nearest first; empty when the store has one branch.
	Places []string `json:"places" example:"Jakarta,Bandung"`
	// FlashSale is set while a flash price applies: price is then the flash
	// price, and compare_at_price the normal one (RFC 0009).
	FlashSale *PublicFlashOfferResponse `json:"flash_sale"`
}

type ShopLinkResponse struct {
	Shop string `json:"shop" enums:"shopee"`
	URL  string `json:"url"`
}

func shopCodes(links map[string]string) []string {
	out := []string{}
	for _, l := range entity.SortedShopLinks(links) {
		out = append(out, l.Shop)
	}
	return out
}

type ProductShopOnlyRequest struct {
	IDs []string `json:"ids" validate:"required,min=1,max=100,dive,uuid"`
	// ShopOnly true sells them only in the online shops they link to, false on the website too.
	ShopOnly bool `json:"shop_only"`
}

type ProductShopOnlyResponse struct {
	// WithoutLink were left as they were: they have no link to an online shop.
	WithoutLink []string `json:"without_link"`
}

func toShopLinks(links map[string]string) []ShopLinkResponse {
	sorted := entity.SortedShopLinks(links)
	out := make([]ShopLinkResponse, len(sorted))
	for i, l := range sorted {
		out[i] = ShopLinkResponse(l)
	}
	return out
}

// ToPublicProductResponse renders the product in loc (RFC 0005).
func ToPublicProductResponse(product *entity.Product, places map[string][]string, loc string) PublicProductResponse {
	slugs := product.Slugs()
	l := product.Localized(loc)
	p := &l
	if p.ShopOnly {
		places = nil
	}
	out := PublicProductResponse{
		Slugs:       slugs,
		ID:          p.ID,
		Category:    toCategoryRef(p.Category),
		Name:        p.Name,
		Slug:        p.Slug,
		Description: p.Description,
		OptionNames: optionNames(p.OptionNames),
		Variants:    make([]PublicProductVariantResponse, len(p.Variants)),
		Images:      toImages(p.Images),
		Specs:       toSpecs(p.Specs),
		ShopLinks:   toShopLinks(p.ShopLinks),
		ShopOnly:    p.ShopOnly,
		Rating:      toProductRating(p.Rating),
		UpdatedAt:   p.UpdatedAt.UTC().Format(time.RFC3339),
	}
	for i, v := range p.Variants {
		available := v.Available()
		out.Variants[i] = PublicProductVariantResponse{
			ID:             v.ID,
			SKU:            v.SKU,
			Options:        options(v.Options),
			Label:          v.Label(p.OptionNames),
			Price:          money.String(v.SellingPrice()),
			CompareAtPrice: money.StringPtr(entity.ShownCompareAt(v)),
			WeightGram:     v.WeightGram,
			InStock:        available > 0,
			LowStock:       available > 0 && available <= entity.LowStockThreshold,
			FlashSale:      toPublicFlashOffer(v.Flash),
			Places:         placesOf(places, v.ID),
		}
	}
	return out
}

// placesOf is never null: with one branch, or sold out, it is empty.
func placesOf(places map[string][]string, id string) []string {
	if p := places[id]; p != nil {
		return p
	}
	return []string{}
}

type PublicProductSummaryResponse struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Slug           string              `json:"slug"`
	Slugs          map[string]string   `json:"slugs"`
	Category       CategoryRefResponse `json:"category"`
	PriceMin       string              `json:"price_min" example:"75000"`
	PriceMax       string              `json:"price_max" example:"85000"`
	CompareAtPrice *string             `json:"compare_at_price" example:"99000"`
	ImageURL       *string             `json:"image_url"`
	InStock        bool                `json:"in_stock"`
	// ShopOnly: sold only in other online shops; in_stock says nothing about them.
	ShopOnly bool `json:"shop_only"`
	// Places are the cities it ships from, the nearest first; empty when the store has one branch.
	Places []string `json:"places" example:"Jakarta,Bandung"`
	// FlashEndsAt is set while a variant sells at a flash price; prices already count it.
	FlashEndsAt *string `json:"flash_ends_at"`
	// Rating is null without reviews, or while they are switched off.
	Rating *RatingResponse `json:"rating"`
}

type PublicProductListResponse struct {
	List       []PublicProductSummaryResponse `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToPublicProductListResponse(r *entity.ProductListResult, places map[string][]string, page, limit int, loc string) PublicProductListResponse {
	out := PublicProductListResponse{
		List:       make([]PublicProductSummaryResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore),
	}
	for i, item := range r.Items {
		s := item.Localized(loc)
		out.List[i] = PublicProductSummaryResponse{
			Slugs:          item.Slugs(),
			ID:             s.ID,
			Name:           s.Name,
			Slug:           s.Slug,
			Category:       toCategoryRef(&s.Category),
			PriceMin:       money.String(s.PriceMin),
			PriceMax:       money.String(s.PriceMax),
			CompareAtPrice: money.StringPtr(s.CompareAtPrice),
			Rating:         toRating(s.Rating),
			ImageURL:       s.ImageURL,
			InStock:        s.Available > 0,
			ShopOnly:       s.ShopOnly,
			Places:         placesOf(places, s.ID),
			FlashEndsAt:    formatTime(s.FlashEndsAt),
		}
		if s.ShopOnly {
			out.List[i].Places = []string{}
		}
	}
	return out
}

type ImageUploadResponse struct {
	URL string `json:"url"`
}
