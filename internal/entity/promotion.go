package entity

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

// PromotionKind is how a promotion gets on an order (RFC 0018).
type PromotionKind string

const (
	// PromotionAuto applies by itself when the cart qualifies.
	PromotionAuto PromotionKind = "auto"
	// PromotionVoucher needs one of its codes.
	PromotionVoucher PromotionKind = "voucher"
)

type PromotionStatus string

const (
	PromotionDraft  PromotionStatus = "draft"
	PromotionActive PromotionStatus = "active"
	PromotionPaused PromotionStatus = "paused"
	PromotionEnded  PromotionStatus = "ended"
)

// PromotionState is the status with the schedule taken into account.
type PromotionState string

const (
	PromotionStateDraft     PromotionState = "draft"
	PromotionStateScheduled PromotionState = "scheduled"
	PromotionStateLive      PromotionState = "live"
	PromotionStatePaused    PromotionState = "paused"
	PromotionStateEnded     PromotionState = "ended"
)

var PromotionStates = []PromotionState{PromotionStateLive, PromotionStateScheduled, PromotionStateDraft,
	PromotionStatePaused, PromotionStateEnded}

type PromotionAudience string

const (
	AudienceEveryone     PromotionAudience = "everyone"
	AudienceMembers      PromotionAudience = "members"
	AudienceNewCustomers PromotionAudience = "new_customers"
	AudienceTiers        PromotionAudience = "tiers"
	AudienceCustomers    PromotionAudience = "customers"
)

type PromotionScope string

const (
	PromotionScopeAll        PromotionScope = "all"
	PromotionScopeCategories PromotionScope = "categories"
	PromotionScopeProducts   PromotionScope = "products"
)

type PromotionReward string

const (
	RewardPercentage   PromotionReward = "percentage"
	RewardFixedAmount  PromotionReward = "fixed_amount"
	RewardBuyXGetY     PromotionReward = "buy_x_get_y"
	RewardFreeShipping PromotionReward = "free_shipping"
)

type PromotionTranslation struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type Promotion struct {
	ID           string
	Kind         PromotionKind
	Status       PromotionStatus
	Name         string
	Description  string
	Translations map[string]PromotionTranslation
	StartsAt     time.Time
	// EndsAt nil: until it is ended by hand.
	EndsAt   *time.Time
	Priority int
	// IsCombinable: may run together with other combinable promotions.
	IsCombinable bool
	// IsListed shows a voucher in the store to everyone who may use it.
	IsListed    bool
	Audience    PromotionAudience
	TierIDs     []string
	CustomerIDs []string
	Scope       PromotionScope
	CategoryIDs []string
	ProductIDs  []string
	// ExcludedIDs are products left out of the scope.
	ExcludedIDs []string
	// MinSpend and MinQuantity count only the items in scope.
	MinSpend    decimal.Decimal
	MinQuantity int
	Reward      PromotionReward
	Percent     decimal.Decimal
	Amount      decimal.Decimal
	// MaxDiscount caps a percentage or the shipping cut; nil for no cap.
	MaxDiscount *decimal.Decimal
	// BuyQuantity pieces paid give GetQuantity free, all of them in the cart.
	BuyQuantity      int
	GetQuantity      int
	UsageLimit       *int
	PerCustomerLimit *int
	Used             int
	DiscountTotal    decimal.Decimal
	CreatedAt        time.Time
	UpdatedAt        time.Time

	// VoucherCount and Code describe a voucher promotion in lists: how many
	// codes it has (at most a few are counted) and its first one.
	VoucherCount int
	Code         string
	// Names are those of its categories, products and customers by id; only
	// when one promotion is read for the admin.
	Names map[string]string
}

func (p *Promotion) State(now time.Time) PromotionState {
	switch {
	case p.Status == PromotionDraft:
		return PromotionStateDraft
	case p.Status == PromotionEnded || p.EndsAt != nil && !now.Before(*p.EndsAt):
		return PromotionStateEnded
	case p.Status == PromotionPaused:
		return PromotionStatePaused
	case now.Before(p.StartsAt):
		return PromotionStateScheduled
	}
	return PromotionStateLive
}

// Localized returns the promotion with its texts in loc.
func (p Promotion) Localized(loc string) Promotion {
	if t, ok := p.Translations[loc]; ok {
		p.Name = pick(t.Name, p.Name)
		p.Description = pick(t.Description, p.Description)
	}
	return p
}

// NeedsCustomer: a guest cannot use it, since who they are matters (RFC 0018 P8).
func (p *Promotion) NeedsCustomer() bool {
	return p.Audience != AudienceEveryone || p.PerCustomerLimit != nil
}

// IsShipping: it takes off shipping, not goods.
func (p *Promotion) IsShipping() bool { return p.Reward == RewardFreeShipping }

// Covers: a product in these categories is part of the promotion.
func (p *Promotion) Covers(productID string, categoryIDs []string) bool {
	return p.covers(&PromotionLine{ProductID: productID, CategoryIDs: categoryIDs})
}

func (p *Promotion) covers(l *PromotionLine) bool {
	if l.IsFlash || slices.Contains(p.ExcludedIDs, l.ProductID) {
		return false
	}
	switch p.Scope {
	case PromotionScopeCategories:
		return slices.ContainsFunc(l.CategoryIDs, func(id string) bool { return slices.Contains(p.CategoryIDs, id) })
	case PromotionScopeProducts:
		return slices.Contains(p.ProductIDs, l.ProductID)
	}
	return true
}

// PromotionCode is one voucher code of a promotion.
type PromotionCode struct {
	ID          string
	PromotionID string
	Code        string
	UsageLimit  *int
	Used        int
	IsActive    bool
	CreatedAt   time.Time
}

func (c *PromotionCode) UsedUp() bool { return c.UsageLimit != nil && c.Used >= *c.UsageLimit }

// PromotionShopper is what promotions ask about who is buying; nil for a guest.
type PromotionShopper struct {
	ID string
	// TierID is empty while loyalty is off.
	TierID string
	// IsNew: no order yet but expired or cancelled ones.
	IsNew bool
	// Used is how often they used each promotion, by its id.
	Used map[string]int
}

// PromotionLine is one cart line as promotions see it.
type PromotionLine struct {
	VariantID string
	ProductID string
	// CategoryIDs are the product's category and every one above it.
	CategoryIDs []string
	Quantity    int
	UnitPrice   decimal.Decimal
	IsFlash     bool
	// BranchID ships the line. What is bought and what comes free with it must
	// be in one order, or one could be cancelled and the other kept.
	BranchID string
}

func (l *PromotionLine) total() decimal.Decimal {
	return l.UnitPrice.Mul(decimal.NewFromInt(int64(l.Quantity)))
}

// OrderPromotion is what an order got from one promotion, copied at the time.
type OrderPromotion struct {
	ID          string
	OrderID     string
	PromotionID string
	VoucherID   *string
	Name        string
	Code        string
	// Discount is off the goods, ShippingDiscount off the shipping cost.
	Discount         decimal.Decimal
	ShippingDiscount decimal.Decimal
	ReleasedAt       *time.Time
	// Items is each variant's share of Discount; input only.
	Items map[string]decimal.Decimal
}

func (o OrderPromotion) total() decimal.Decimal { return o.Discount.Add(o.ShippingDiscount) }

// PromotionFilter narrows the admin's list.
type PromotionFilter struct {
	Query  string
	States []PromotionState
	Kinds  []PromotionKind
	Page   int
	Limit  int
}

// PromotionUse is one order that used a promotion.
type PromotionUse struct {
	OrderPromotion
	OrderNo     string
	OrderStatus OrderStatus
	Customer    string
	OrderTotal  decimal.Decimal
	CreatedAt   time.Time
}
