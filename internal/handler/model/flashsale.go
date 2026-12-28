package model

import (
	"fmt"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/ports/usecase"
)

// Requests

type FlashSaleRequest struct {
	// Title is for the admin only, e.g. "Flash sale 12.12 siang".
	Title string `json:"title" validate:"required,max=100"`
	// StartsAt and EndsAt are RFC 3339 times.
	StartsAt time.Time `json:"starts_at" validate:"required"`
	EndsAt   time.Time `json:"ends_at" validate:"required"`
	// IsActive defaults to true; false stops a running session at once.
	IsActive *bool                  `json:"is_active"`
	Items    []FlashSaleItemRequest `json:"items" validate:"required,min=1,max=100,dive"`
}

type FlashSaleItemRequest struct {
	VariantID string `json:"variant_id" validate:"required,uuid"`
	// FlashPrice in whole rupiah as a decimal string, below the normal price.
	FlashPrice string `json:"flash_price" validate:"required" example:"49000"`
	Quota      int    `json:"quota" validate:"min=1,max=100000" example:"50"`
	// PerCustomerLimit null means no limit; with one, only signed-in shoppers
	// get the flash price.
	PerCustomerLimit *int `json:"per_customer_limit" validate:"omitempty,min=1,max=99" example:"2"`
}

func (r FlashSaleRequest) Input() (usecase.FlashSaleInput, error) {
	var dec DecimalFields
	active := true
	if r.IsActive != nil {
		active = *r.IsActive
	}
	in := usecase.FlashSaleInput{Title: r.Title, StartsAt: r.StartsAt, EndsAt: r.EndsAt, IsActive: active,
		Items: make([]usecase.FlashSaleItemInput, len(r.Items))}
	for i, it := range r.Items {
		in.Items[i] = usecase.FlashSaleItemInput{
			VariantID:        it.VariantID,
			FlashPrice:       dec.Parse(fmt.Sprintf("items[%d].flash_price", i), it.FlashPrice),
			Quota:            it.Quota,
			PerCustomerLimit: it.PerCustomerLimit,
		}
	}
	return in, dec.Err()
}

// Admin responses

type FlashSaleResponse struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
	IsActive bool   `json:"is_active"`
	// Status is computed at the server's time.
	Status    string                  `json:"status" enums:"scheduled,live,ended,inactive"`
	ItemCount int                     `json:"item_count"`
	Quota     int                     `json:"quota"`
	Sold      int                     `json:"sold"`
	Items     []FlashSaleItemResponse `json:"items"`
	CreatedAt string                  `json:"created_at"`
	UpdatedAt string                  `json:"updated_at"`
}

type FlashSaleItemResponse struct {
	ID           string  `json:"id"`
	VariantID    string  `json:"variant_id"`
	ProductID    string  `json:"product_id"`
	ProductName  string  `json:"product_name"`
	VariantLabel string  `json:"variant_label"`
	SKU          string  `json:"sku"`
	ImageURL     *string `json:"image_url"`
	// Price is the variant's normal price now.
	Price            string `json:"price" example:"75000"`
	FlashPrice       string `json:"flash_price" example:"49000"`
	Quota            int    `json:"quota"`
	Sold             int    `json:"sold"`
	PerCustomerLimit *int   `json:"per_customer_limit"`
	// Available is the variant's stock that is not reserved.
	Available int `json:"available"`
	// ForSale is false when the product, variant or category is off sale.
	ForSale bool `json:"for_sale"`
}

type FlashSaleListResponse struct {
	List []FlashSaleResponse `json:"list"`
	// ServerTime lets the admin compare schedules with the server's clock.
	ServerTime string `json:"server_time"`
}

func ToFlashSaleResponse(s *entity.FlashSale) FlashSaleResponse {
	out := FlashSaleResponse{
		ID: s.ID, Title: s.Title, IsActive: s.IsActive,
		StartsAt:  s.StartsAt.UTC().Format(time.RFC3339),
		EndsAt:    s.EndsAt.UTC().Format(time.RFC3339),
		Status:    string(s.Status(clock.Now())),
		ItemCount: len(s.Items),
		Items:     make([]FlashSaleItemResponse, len(s.Items)),
		CreatedAt: s.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: s.UpdatedAt.UTC().Format(time.RFC3339),
	}
	for i, it := range s.Items {
		out.Quota += it.Quota
		out.Sold += it.Sold
		out.Items[i] = FlashSaleItemResponse{
			ID: it.ID, VariantID: it.VariantID, ProductID: it.Product.ID, ProductName: it.Product.Name,
			VariantLabel: it.Variant.Label(it.Product.OptionNames), SKU: it.Variant.SKU, ImageURL: it.ImageURL,
			Price: money.String(it.Variant.Price), FlashPrice: money.String(it.FlashPrice),
			Quota: it.Quota, Sold: it.Sold, PerCustomerLimit: it.PerCustomerLimit,
			Available: max(it.Variant.Available(), 0), ForSale: it.Buyable(),
		}
	}
	return out
}

func ToFlashSaleListResponse(list []entity.FlashSale) FlashSaleListResponse {
	out := FlashSaleListResponse{List: make([]FlashSaleResponse, len(list)),
		ServerTime: clock.Now().Format(time.RFC3339)}
	for i := range list {
		out.List[i] = ToFlashSaleResponse(&list[i])
	}
	return out
}

type FlashVariantResponse struct {
	VariantID     string  `json:"variant_id"`
	ProductID     string  `json:"product_id"`
	ProductName   string  `json:"product_name"`
	VariantLabel  string  `json:"variant_label"`
	SKU           string  `json:"sku"`
	ImageURL      *string `json:"image_url"`
	Price         string  `json:"price" example:"75000"`
	Available     int     `json:"available"`
	ProductStatus string  `json:"product_status" enums:"draft,active,archived"`
	// ForSale is false when the product, variant or category is off sale.
	ForSale bool `json:"for_sale"`
}

type FlashVariantListResponse struct {
	List []FlashVariantResponse `json:"list"`
}

func ToFlashVariantListResponse(list []entity.FlashVariant) FlashVariantListResponse {
	out := FlashVariantListResponse{List: make([]FlashVariantResponse, len(list))}
	for i, v := range list {
		line := entity.CartLine{Variant: v.Variant, Product: v.Product, CategoryActive: true}
		out.List[i] = FlashVariantResponse{
			VariantID: v.Variant.ID, ProductID: v.Product.ID, ProductName: v.Product.Name,
			VariantLabel: v.Variant.Label(v.Product.OptionNames), SKU: v.Variant.SKU, ImageURL: v.ImageURL,
			Price: money.String(v.Variant.Price), Available: max(v.Variant.Available(), 0),
			ProductStatus: string(v.Product.Status), ForSale: line.Buyable(),
		}
	}
	return out
}

// Storefront responses: percentages, never exact quota (RFC 0009 §5).

type PublicFlashSaleResponse struct {
	// ServerTime drives the countdown, not the device clock.
	ServerTime string `json:"server_time"`
	StartsAt   string `json:"starts_at"`
	EndsAt     string `json:"ends_at"`
	// Live is false for the next session, shown before it starts.
	Live  bool                          `json:"live"`
	Items []PublicFlashSaleItemResponse `json:"items"`
}

type PublicFlashSaleItemResponse struct {
	ProductID    string            `json:"product_id"`
	VariantID    string            `json:"variant_id"`
	ProductName  string            `json:"product_name"`
	ProductSlug  string            `json:"product_slug"`
	Slugs        map[string]string `json:"slugs"`
	VariantLabel string            `json:"variant_label"`
	ImageURL     *string           `json:"image_url"`
	FlashPrice   string            `json:"flash_price" example:"49000"`
	// Price is the struck-through price: the normal price, or the compare-at price when higher.
	Price       string `json:"price" example:"75000"`
	SoldPercent int    `json:"sold_percent"`
	// SoldOut: the quota is used up, or no stock is left.
	SoldOut bool `json:"sold_out"`
}

// PublicFlashSaleEnvelope wraps the session: null when there is none.
type PublicFlashSaleEnvelope struct {
	FlashSale *PublicFlashSaleResponse `json:"flash_sale"`
}

func ToPublicFlashSaleEnvelope(s *entity.FlashSale, loc string) PublicFlashSaleEnvelope {
	if s == nil {
		return PublicFlashSaleEnvelope{}
	}
	now := clock.Now()
	out := &PublicFlashSaleResponse{
		ServerTime: now.Format(time.RFC3339),
		StartsAt:   s.StartsAt.UTC().Format(time.RFC3339),
		EndsAt:     s.EndsAt.UTC().Format(time.RFC3339),
		Live:       s.Status(now) == entity.FlashSaleLive,
		Items:      make([]PublicFlashSaleItemResponse, len(s.Items)),
	}
	for i, it := range s.Items {
		p := it.Product
		slugs := p.Slugs()
		p.Variants = []entity.ProductVariant{it.Variant}
		p = p.Localized(loc)
		v := p.Variants[0]
		v.Flash = &entity.FlashOffer{Price: it.FlashPrice}
		out.Items[i] = PublicFlashSaleItemResponse{
			ProductID: p.ID, VariantID: v.ID, ProductName: p.Name, ProductSlug: p.Slug, Slugs: slugs,
			VariantLabel: v.Label(p.OptionNames), ImageURL: it.ImageURL,
			FlashPrice:  money.String(it.FlashPrice),
			Price:       money.String(*entity.ShownCompareAt(v)),
			SoldPercent: it.SoldPercent(),
			SoldOut:     it.Remaining() == 0 || v.Available() <= 0,
		}
	}
	return PublicFlashSaleEnvelope{FlashSale: out}
}

// PublicFlashOfferResponse is a variant's live flash price on the product page and in the cart.
type PublicFlashOfferResponse struct {
	EndsAt      string `json:"ends_at"`
	SoldPercent int    `json:"sold_percent"`
	// PerCustomerLimit null means no limit; with one, the shopper must sign in.
	PerCustomerLimit *int `json:"per_customer_limit"`
}

func toPublicFlashOffer(f *entity.FlashOffer) *PublicFlashOfferResponse {
	if f == nil {
		return nil
	}
	return &PublicFlashOfferResponse{
		EndsAt: f.EndsAt.UTC().Format(time.RFC3339), SoldPercent: f.SoldPercent(),
		PerCustomerLimit: f.PerCustomerLimit,
	}
}
