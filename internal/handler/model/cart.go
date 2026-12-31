package model

import (
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
)

type CartAddRequest struct {
	VariantID string `json:"variant_id" validate:"required,uuid"`
	Quantity  int    `json:"quantity" validate:"min=1,max=99" example:"1"`
}

type CartSetRequest struct {
	// Quantity 0 removes the item.
	Quantity int `json:"quantity" validate:"min=0,max=99" example:"2"`
}

type CartResponse struct {
	// Token is present only when this call created a guest cart: send it back
	// as X-Cart-Token from now on.
	Token *string            `json:"token,omitempty"`
	Items []CartItemResponse `json:"items"`
	// ItemCount counts pieces, problem lines included (for the cart badge).
	ItemCount int `json:"item_count"`
	// Subtotal and WeightGram count only lines without a problem.
	Subtotal    string `json:"subtotal" example:"150000"`
	WeightGram  int    `json:"weight_gram"`
	HasProblems bool   `json:"has_problems"`
	// Groups are the parcels the cart becomes, one per branch that ships; empty when the store has one
	// branch. Lines with a problem are in none. The address given at checkout may change them.
	Groups []CartGroupResponse `json:"groups"`
	// Promotions is null for a cart with nothing to buy.
	Promotions *CartPromotionsResponse `json:"promotions"`
}

type CartGroupResponse struct {
	Branch     OrderBranchResponse `json:"branch"`
	VariantIDs []string            `json:"variant_ids"`
}

type CartItemResponse struct {
	VariantID      string            `json:"variant_id"`
	ProductID      string            `json:"product_id"`
	ProductName    string            `json:"product_name"`
	ProductSlug    string            `json:"product_slug"`
	VariantLabel   string            `json:"variant_label" example:"M / Merah"`
	Options        map[string]string `json:"options"`
	SKU            string            `json:"sku"`
	ImageURL       *string           `json:"image_url"`
	Price          string            `json:"price" example:"75000"`
	CompareAtPrice *string           `json:"compare_at_price" example:"99000"`
	Quantity       int               `json:"quantity"`
	// MaxQuantity is the most this line may hold now (stock, at most 99); 0 when it cannot be bought.
	MaxQuantity int `json:"max_quantity"`
	// Problem is empty when the line can be bought as it stands. flash_limit:
	// more than the flash sale allows; lower it to max_quantity.
	Problem   string `json:"problem" enums:",unavailable,out_of_stock,insufficient_stock,flash_limit"`
	LineTotal string `json:"line_total" example:"150000"`
	// FlashSale is set while the line is priced at a flash price: price is
	// then the flash price, compare_at_price the normal one (RFC 0009 §4).
	FlashSale *PublicFlashOfferResponse `json:"flash_sale"`
}

// ToCartResponse renders names and option labels in loc (RFC 0005).
func ToCartResponse(v *entity.CartView, loc string) CartResponse {
	out := CartResponse{
		Items:       make([]CartItemResponse, len(v.Lines)),
		ItemCount:   v.ItemCount(),
		Subtotal:    money.String(v.Subtotal()),
		WeightGram:  v.WeightGram(),
		HasProblems: v.HasProblems(),
		Promotions:  toCartPromotions(v, loc),
	}
	out.Groups = make([]CartGroupResponse, len(v.Groups))
	for i, g := range v.Groups {
		out.Groups[i] = CartGroupResponse{Branch: toOrderBranch(&g.Branch), VariantIDs: make([]string, len(g.Lines))}
		for k, l := range g.Lines {
			out.Groups[i].VariantIDs[k] = l.Variant.ID
		}
	}
	if v.Token != "" {
		out.Token = &v.Token
	}
	for i, l := range v.Lines {
		p := l.Product
		p.Variants = []entity.ProductVariant{l.Variant}
		p = p.Localized(loc)
		variant := p.Variants[0]
		out.Items[i] = CartItemResponse{
			VariantID:      l.Variant.ID,
			ProductID:      p.ID,
			ProductName:    p.Name,
			ProductSlug:    p.Slug,
			VariantLabel:   variant.Label(p.OptionNames),
			Options:        options(variant.Options),
			SKU:            variant.SKU,
			ImageURL:       l.ImageURL,
			Price:          money.String(l.UnitPrice()),
			CompareAtPrice: money.StringPtr(l.CompareAt()),
			Quantity:       l.Item.Quantity,
			MaxQuantity:    l.MaxQuantity(),
			Problem:        l.Problem(),
			LineTotal:      money.String(l.Total()),
			FlashSale:      toPublicFlashOffer(l.Flash()),
		}
	}
	return out
}
