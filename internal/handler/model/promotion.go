package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

// What shoppers see (RFC 0018 §6)

// PublicPromotionResponse is a promotion's terms; the store words them itself.
type PublicPromotionResponse struct {
	ID          string `json:"id"`
	Kind        string `json:"kind" enums:"auto,voucher"`
	Name        string `json:"name" example:"Diskon Akhir Tahun"`
	Description string `json:"description"`
	// Code is set for a voucher.
	Code     *string `json:"code" example:"HEMAT50"`
	Audience string  `json:"audience" enums:"everyone,members,new_customers,tiers,customers"`
	// LoginRequired: the shopper is a guest, and this is for customers only.
	LoginRequired bool   `json:"login_required"`
	Scope         string `json:"scope" enums:"all,categories,products"`
	// MinSpend and MinQuantity count only the items in scope; 0 for none.
	MinSpend    string `json:"min_spend" example:"100000"`
	MinQuantity int    `json:"min_quantity"`
	Reward      string `json:"reward" enums:"percentage,fixed_amount,buy_x_get_y,free_shipping"`
	// Percent goes with percentage, Amount with fixed_amount, the quantities with buy_x_get_y.
	Percent string `json:"percent" example:"10"`
	Amount  string `json:"amount" example:"25000"`
	// MaxDiscount caps percentage and free_shipping; null for no cap.
	MaxDiscount      *string    `json:"max_discount" example:"50000"`
	BuyQuantity      int        `json:"buy_quantity"`
	GetQuantity      int        `json:"get_quantity"`
	PerCustomerLimit *int       `json:"per_customer_limit"`
	EndsAt           *time.Time `json:"ends_at"`
	// UsedPercent of the limit, 0 to 100; null without one.
	UsedPercent *int `json:"used_percent"`
}

func toPublicPromotion(p *entity.Promotion, code *entity.PromotionCode, guest bool, loc string) PublicPromotionResponse {
	l := p.Localized(loc)
	out := PublicPromotionResponse{ID: p.ID, Kind: string(p.Kind), Name: l.Name, Description: l.Description,
		Audience: string(p.Audience), LoginRequired: guest && p.NeedsCustomer(), Scope: string(p.Scope),
		MinSpend: money.String(p.MinSpend), MinQuantity: p.MinQuantity, Reward: string(p.Reward),
		Percent: p.Percent.String(), Amount: money.String(p.Amount), MaxDiscount: money.StringPtr(p.MaxDiscount),
		BuyQuantity: p.BuyQuantity, GetQuantity: p.GetQuantity, PerCustomerLimit: p.PerCustomerLimit, EndsAt: p.EndsAt}
	if code != nil {
		out.Code = &code.Code
	}
	if n := p.UsageLimit; n != nil {
		out.UsedPercent = new(min(p.Used*100 / *n, 100))
	}
	return out
}

type PublicPromotionListResponse struct {
	List []PublicPromotionResponse `json:"list"`
}

func ToPublicPromotionListResponse(rows []entity.PromotionVoucherInput, guest bool, loc string) PublicPromotionListResponse {
	out := PublicPromotionListResponse{List: make([]PublicPromotionResponse, len(rows))}
	for i, r := range rows {
		out.List[i] = toPublicPromotion(r.Promotion, r.Voucher, guest, loc)
	}
	return out
}

type SaveVoucherRequest struct {
	Code string `json:"code" validate:"required,max=30" example:"HEMAT50"`
}

// AppliedPromotionResponse is what one promotion takes off.
type AppliedPromotionResponse struct {
	PromotionID string `json:"promotion_id"`
	Name        string `json:"name"`
	// Code is empty for an automatic promotion.
	Code string `json:"code"`
	// Discount is off the goods, ShippingDiscount off the shipping cost.
	Discount         string `json:"discount" example:"15000"`
	ShippingDiscount string `json:"shipping_discount" example:"0"`
}

// RejectedVoucherResponse is a code that was given and does not apply.
type RejectedVoucherResponse struct {
	Code string `json:"code"`
	// Name is empty when the code is not_found.
	Name   string `json:"name"`
	Reason string `json:"reason" enums:"not_found,not_started,ended,used_up,customer_limit,login_required,not_for_you,no_items,min_spend,min_quantity,needs_delivery,no_shipping_fee,one_per_kind,not_combinable,better_promo"`
	// MissingAmount goes with min_spend, MissingQuantity with min_quantity.
	MissingAmount   string `json:"missing_amount" example:"0"`
	MissingQuantity int    `json:"missing_quantity"`
}

// PromotionPricingResponse is the cart's price with promotions.
type PromotionPricingResponse struct {
	Discount         string `json:"discount" example:"15000"`
	ShippingDiscount string `json:"shipping_discount" example:"10000"`
	// Total is what the shopper pays: send it as expected_total.
	Total    string                     `json:"total" example:"143000"`
	Applied  []AppliedPromotionResponse `json:"applied"`
	Rejected []RejectedVoucherResponse  `json:"rejected"`
}

func toPromotionPricing(q *usecase.ShippingQuote, rate *entity.ShippingRate, loc string) PromotionPricingResponse {
	var p entity.PromotionPricing
	total := q.Subtotal
	if rate == nil {
		p = q.Promotions.Price(nil)
	} else {
		p = q.Promotions.Price(&rate.Price)
		total = total.Add(rate.Price)
	}
	out := PromotionPricingResponse{Discount: money.String(p.Discount), ShippingDiscount: money.String(p.ShippingDiscount),
		Total: money.String(total.Sub(p.Discount).Sub(p.ShippingDiscount)), Applied: toApplied(&p, loc),
		Rejected: make([]RejectedVoucherResponse, len(p.Rejected))}
	for i, r := range p.Rejected {
		out.Rejected[i] = RejectedVoucherResponse{Code: r.Code, Reason: string(r.Reason),
			MissingAmount: money.String(r.MissingAmount), MissingQuantity: r.MissingQuantity}
		// Do not reveal a promotion that is still a draft.
		if r.Promotion != nil && r.Reason != entity.ReasonNotFound {
			out.Rejected[i].Name = r.Promotion.Localized(loc).Name
		}
	}
	return out
}

func toApplied(p *entity.PromotionPricing, loc string) []AppliedPromotionResponse {
	out := make([]AppliedPromotionResponse, len(p.Applied))
	for i, a := range p.Applied {
		out[i] = AppliedPromotionResponse{PromotionID: a.Promotion.ID, Name: a.Promotion.Localized(loc).Name,
			Discount: money.String(a.Discount), ShippingDiscount: money.String(a.Shipping)}
		if a.Voucher != nil {
			out[i].Code = a.Voucher.Code
		}
	}
	return out
}

// VoucherChoiceResponse is a voucher the shopper could pick for this cart.
type VoucherChoiceResponse struct {
	PublicPromotionResponse
	// Reason it does not apply; empty when it does. needs_delivery can be
	// picked: its saving is known once a delivery is chosen.
	Reason          string `json:"reason" enums:",used_up,customer_limit,login_required,not_for_you,no_items,min_spend,min_quantity,needs_delivery"`
	MissingAmount   string `json:"missing_amount" example:"20000"`
	MissingQuantity int    `json:"missing_quantity"`
	// Saving is what it takes off on its own.
	Saving string `json:"saving" example:"25000"`
}

func toVoucherChoices(c *entity.PromotionCart, loc string) []VoucherChoiceResponse {
	out := []VoucherChoiceResponse{}
	for _, v := range c.Choices(nil) {
		if v.Reason == entity.ReasonLoginRequired && v.Promotion.Audience == entity.AudienceCustomers ||
			v.Reason == entity.ReasonNotForYou || v.Reason == entity.ReasonCustomerLimit {
			continue
		}
		out = append(out, VoucherChoiceResponse{PublicPromotionResponse: toPublicPromotion(v.Promotion, v.Voucher, c.Shopper == nil, loc),
			Reason: string(v.Reason), MissingAmount: money.String(v.MissingAmount), MissingQuantity: v.MissingQuantity,
			Saving: money.String(v.Saving)})
	}
	return out
}

// CartPromotionsResponse is what applies by itself, before delivery and vouchers.
type CartPromotionsResponse struct {
	Discount string `json:"discount" example:"15000"`
	// Total is the subtotal less Discount.
	Total   string                     `json:"total" example:"135000"`
	Applied []AppliedPromotionResponse `json:"applied"`
	// FreeShipping is the automatic cut on shipping the cart already earned.
	FreeShipping *PublicPromotionResponse `json:"free_shipping"`
	// Hint is the automatic promotion the cart is closest to.
	Hint *PromotionHintResponse `json:"hint"`
}

type PromotionHintResponse struct {
	PublicPromotionResponse
	// One of the two is above 0.
	MissingAmount   string `json:"missing_amount" example:"20000"`
	MissingQuantity int    `json:"missing_quantity"`
}

func toCartPromotions(v *entity.CartView, loc string) *CartPromotionsResponse {
	c := v.Promotions
	if c == nil {
		return nil
	}
	p := c.Price(nil)
	guest := c.Shopper == nil
	out := &CartPromotionsResponse{Discount: money.String(p.Discount), Total: money.String(v.Subtotal().Sub(p.Discount)),
		Applied: toApplied(&p, loc)}
	if f := c.FreeShipping(&p); f != nil {
		out.FreeShipping = new(toPublicPromotion(f, nil, guest, loc))
	}
	if h := c.Hint(); h != nil {
		out.Hint = &PromotionHintResponse{PublicPromotionResponse: toPublicPromotion(h.Promotion, nil, guest, loc),
			MissingAmount: money.String(h.MissingAmount), MissingQuantity: h.MissingQuantity}
	}
	return out
}

// OrderPromotionResponse is what the order got from a promotion, as it was then.
type OrderPromotionResponse struct {
	PromotionID string `json:"promotion_id"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	Discount    string `json:"discount"`
	// ShippingDiscount is already taken off shipping_cost.
	ShippingDiscount string `json:"shipping_discount"`
}

func toOrderPromotions(rows []entity.OrderPromotion) []OrderPromotionResponse {
	out := make([]OrderPromotionResponse, len(rows))
	for i, r := range rows {
		out[i] = OrderPromotionResponse{PromotionID: r.PromotionID, Name: r.Name, Code: r.Code,
			Discount: money.String(r.Discount), ShippingDiscount: money.String(r.ShippingDiscount)}
	}
	return out
}

// Admin

type PromotionTranslationRequest struct {
	Name        string `json:"name" validate:"max=100"`
	Description string `json:"description" validate:"max=500"`
}

type PromotionRequest struct {
	Kind        string `json:"kind" validate:"required,oneof=auto voucher" enums:"auto,voucher"`
	Name        string `json:"name" validate:"required,max=100" example:"Diskon Akhir Tahun"`
	Description string `json:"description" validate:"max=500"`
	// Translations by language, e.g. {"en": {"name": "Year End Sale"}}.
	Translations map[string]PromotionTranslationRequest `json:"translations" validate:"dive"`
	StartsAt     time.Time                              `json:"starts_at" validate:"required"`
	// EndsAt null: until it is ended by hand.
	EndsAt       *time.Time `json:"ends_at"`
	Priority     int        `json:"priority" validate:"min=0,max=1000"`
	IsCombinable bool       `json:"is_combinable"`
	// IsListed shows a voucher in the store; without it only who knows the code can use it.
	IsListed    bool     `json:"is_listed"`
	Audience    string   `json:"audience" validate:"required" enums:"everyone,members,new_customers,tiers,customers"`
	TierIDs     []string `json:"tier_ids"`
	CustomerIDs []string `json:"customer_ids"`
	Scope       string   `json:"scope" validate:"required" enums:"all,categories,products"`
	CategoryIDs []string `json:"category_ids"`
	ProductIDs  []string `json:"product_ids"`
	// ExcludedIDs are products left out of all or categories.
	ExcludedIDs []string `json:"excluded_ids"`
	MinSpend    *string  `json:"min_spend" example:"100000"`
	MinQuantity int      `json:"min_quantity"`
	Reward      string   `json:"reward" validate:"required" enums:"percentage,fixed_amount,buy_x_get_y,free_shipping"`
	Percent     *string  `json:"percent" example:"10"`
	Amount      *string  `json:"amount" example:"25000"`
	MaxDiscount *string  `json:"max_discount" example:"50000"`
	BuyQuantity int      `json:"buy_quantity"`
	GetQuantity int      `json:"get_quantity"`
	// Limits are null for none.
	UsageLimit       *int `json:"usage_limit"`
	PerCustomerLimit *int `json:"per_customer_limit"`
	// Code and Activate are read only when creating.
	Code     string `json:"code" validate:"max=30" example:"HEMAT50"`
	Activate bool   `json:"activate"`
}

func (r PromotionRequest) Input() (usecase.PromotionInput, error) {
	var dec DecimalFields
	p := entity.Promotion{Kind: entity.PromotionKind(r.Kind), Name: r.Name, Description: r.Description,
		Translations: make(map[string]entity.PromotionTranslation, len(r.Translations)),
		StartsAt:     r.StartsAt.UTC(), Priority: r.Priority, IsCombinable: r.IsCombinable, IsListed: r.IsListed,
		Audience: entity.PromotionAudience(r.Audience), TierIDs: r.TierIDs, CustomerIDs: r.CustomerIDs,
		Scope: entity.PromotionScope(r.Scope), CategoryIDs: r.CategoryIDs, ProductIDs: r.ProductIDs, ExcludedIDs: r.ExcludedIDs,
		MinSpend: optionalOrZero(&dec, "min_spend", r.MinSpend), MinQuantity: r.MinQuantity,
		Reward: entity.PromotionReward(r.Reward), Percent: optionalOrZero(&dec, "percent", r.Percent),
		Amount: optionalOrZero(&dec, "amount", r.Amount), MaxDiscount: dec.Optional("max_discount", r.MaxDiscount),
		BuyQuantity: r.BuyQuantity, GetQuantity: r.GetQuantity, UsageLimit: r.UsageLimit, PerCustomerLimit: r.PerCustomerLimit}
	if r.EndsAt != nil {
		p.EndsAt = new(r.EndsAt.UTC())
	}
	for loc, t := range r.Translations {
		p.Translations[loc] = entity.PromotionTranslation{Name: t.Name, Description: t.Description}
	}
	return usecase.PromotionInput{Promotion: p, Activate: r.Activate, Code: r.Code}, dec.Err()
}

type PromotionTargetResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AdminPromotionResponse struct {
	ID   string `json:"id"`
	Kind string `json:"kind" enums:"auto,voucher"`
	// State is the status with the schedule taken into account.
	State string `json:"state" enums:"draft,scheduled,live,paused,ended"`
	// Status: ended cannot change any more; one past its schedule still can.
	Status           string                                 `json:"status" enums:"draft,active,paused,ended"`
	Name             string                                 `json:"name"`
	Description      string                                 `json:"description"`
	Translations     map[string]entity.PromotionTranslation `json:"translations"`
	StartsAt         time.Time                              `json:"starts_at"`
	EndsAt           *time.Time                             `json:"ends_at"`
	Priority         int                                    `json:"priority"`
	IsCombinable     bool                                   `json:"is_combinable"`
	IsListed         bool                                   `json:"is_listed"`
	Audience         string                                 `json:"audience" enums:"everyone,members,new_customers,tiers,customers"`
	TierIDs          []string                               `json:"tier_ids"`
	Scope            string                                 `json:"scope" enums:"all,categories,products"`
	MinSpend         string                                 `json:"min_spend"`
	MinQuantity      int                                    `json:"min_quantity"`
	Reward           string                                 `json:"reward" enums:"percentage,fixed_amount,buy_x_get_y,free_shipping"`
	Percent          string                                 `json:"percent"`
	Amount           string                                 `json:"amount"`
	MaxDiscount      *string                                `json:"max_discount"`
	BuyQuantity      int                                    `json:"buy_quantity"`
	GetQuantity      int                                    `json:"get_quantity"`
	UsageLimit       *int                                   `json:"usage_limit"`
	PerCustomerLimit *int                                   `json:"per_customer_limit"`
	// Used counts orders, not those that expired or were cancelled.
	Used          int       `json:"used"`
	DiscountTotal string    `json:"discount_total"`
	CreatedAt     time.Time `json:"created_at"`
	// Code is the first code; VoucherCount stops at 1000. Only in the list.
	Code         string `json:"code"`
	VoucherCount int    `json:"voucher_count"`
	// The targets are empty in the list.
	Categories []PromotionTargetResponse `json:"categories"`
	Products   []PromotionTargetResponse `json:"products"`
	Excluded   []PromotionTargetResponse `json:"excluded"`
	Customers  []PromotionTargetResponse `json:"customers"`
}

func ToAdminPromotionResponse(p *entity.Promotion) AdminPromotionResponse {
	targets := func(ids []string) []PromotionTargetResponse {
		out := make([]PromotionTargetResponse, len(ids))
		for i, id := range ids {
			out[i] = PromotionTargetResponse{ID: id, Name: p.Names[id]}
		}
		return out
	}
	out := AdminPromotionResponse{ID: p.ID, Kind: string(p.Kind), State: string(p.State(clock.Now())), Status: string(p.Status),
		Name: p.Name, Description: p.Description, Translations: p.Translations, StartsAt: p.StartsAt, EndsAt: p.EndsAt,
		Priority: p.Priority, IsCombinable: p.IsCombinable, IsListed: p.IsListed, Audience: string(p.Audience),
		TierIDs: append([]string{}, p.TierIDs...), Scope: string(p.Scope), MinSpend: money.String(p.MinSpend),
		MinQuantity: p.MinQuantity, Reward: string(p.Reward), Percent: p.Percent.String(), Amount: money.String(p.Amount),
		MaxDiscount: money.StringPtr(p.MaxDiscount), BuyQuantity: p.BuyQuantity, GetQuantity: p.GetQuantity,
		UsageLimit: p.UsageLimit, PerCustomerLimit: p.PerCustomerLimit, Used: p.Used, DiscountTotal: money.String(p.DiscountTotal),
		CreatedAt: p.CreatedAt, Code: p.Code, VoucherCount: p.VoucherCount, Categories: targets(p.CategoryIDs),
		Products: targets(p.ProductIDs), Excluded: targets(p.ExcludedIDs), Customers: targets(p.CustomerIDs)}
	if out.Translations == nil {
		out.Translations = map[string]entity.PromotionTranslation{}
	}
	return out
}

type AdminPromotionListResponse struct {
	List       []AdminPromotionResponse       `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToAdminPromotionListResponse(rows []entity.Promotion, page, limit int, more bool) AdminPromotionListResponse {
	out := AdminPromotionListResponse{List: make([]AdminPromotionResponse, len(rows)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i := range rows {
		out.List[i] = ToAdminPromotionResponse(&rows[i])
	}
	return out
}

type PromotionStatusRequest struct {
	Action string `json:"action" validate:"required,oneof=activate pause end" enums:"activate,pause,end"`
}

type AddVouchersRequest struct {
	// Code adds one; leave it empty and set Count for random codes.
	Code string `json:"code" validate:"max=30" example:"IG50"`
	// Count random codes, at most 1000, each after Prefix.
	Count      int    `json:"count" validate:"min=0,max=1000"`
	Prefix     string `json:"prefix" validate:"max=20" example:"VIP-"`
	UsageLimit *int   `json:"usage_limit"`
}

type AddVouchersResponse struct {
	Added int `json:"added"`
}

type UpdateVoucherRequest struct {
	UsageLimit *int `json:"usage_limit"`
	IsActive   bool `json:"is_active"`
}

type VoucherResponse struct {
	ID         string    `json:"id"`
	Code       string    `json:"code"`
	UsageLimit *int      `json:"usage_limit"`
	Used       int       `json:"used"`
	IsActive   bool      `json:"is_active"`
	CreatedAt  time.Time `json:"created_at"`
}

func ToVoucherResponse(v *entity.PromotionCode) VoucherResponse {
	return VoucherResponse{ID: v.ID, Code: v.Code, UsageLimit: v.UsageLimit, Used: v.Used, IsActive: v.IsActive, CreatedAt: v.CreatedAt}
}

type VoucherListResponse struct {
	List       []VoucherResponse              `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToVoucherListResponse(rows []entity.PromotionCode, page, limit int, more bool) VoucherListResponse {
	out := VoucherListResponse{List: make([]VoucherResponse, len(rows)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i := range rows {
		out.List[i] = ToVoucherResponse(&rows[i])
	}
	return out
}

type PromotionOrderResponse struct {
	OrderNo          string `json:"order_no"`
	OrderStatus      string `json:"order_status"`
	Customer         string `json:"customer"`
	Code             string `json:"code"`
	Discount         string `json:"discount"`
	ShippingDiscount string `json:"shipping_discount"`
	OrderTotal       string `json:"order_total"`
	// IsReleased: the order fell through, so it no longer counts as a use.
	IsReleased bool      `json:"is_released"`
	CreatedAt  time.Time `json:"created_at"`
}

type PromotionOrderListResponse struct {
	List       []PromotionOrderResponse       `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToPromotionOrderListResponse(rows []entity.PromotionUse, page, limit int, more bool) PromotionOrderListResponse {
	out := PromotionOrderListResponse{List: make([]PromotionOrderResponse, len(rows)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i, r := range rows {
		out.List[i] = PromotionOrderResponse{OrderNo: r.OrderNo, OrderStatus: string(r.OrderStatus), Customer: r.Customer,
			Code: r.Code, Discount: money.String(r.Discount), ShippingDiscount: money.String(r.ShippingDiscount),
			OrderTotal: money.String(r.OrderTotal), IsReleased: r.ReleasedAt != nil, CreatedAt: r.CreatedAt}
	}
	return out
}
