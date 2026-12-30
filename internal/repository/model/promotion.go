package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

type Promotion struct {
	ID               string `gorm:"primaryKey"`
	Kind             string
	Status           string
	Name             string
	Description      string
	Translations     JSONObject[entity.PromotionTranslation]
	StartsAt         time.Time
	EndsAt           *time.Time
	Priority         int
	IsCombinable     bool
	IsListed         bool
	Audience         string
	TierIDs          JSONStrings `gorm:"column:tier_ids"`
	Scope            string
	MinSpend         decimal.Decimal
	MinQuantity      int
	Reward           string
	Percent          decimal.Decimal
	Amount           decimal.Decimal
	MaxDiscount      *decimal.Decimal
	BuyQuantity      int
	GetQuantity      int
	UsageLimit       *int
	PerCustomerLimit *int
	Used             int
	DiscountTotal    decimal.Decimal
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (Promotion) TableName() string { return "promotions" }

func ToPromotionModel(p *entity.Promotion) *Promotion {
	return &Promotion{ID: p.ID, Kind: string(p.Kind), Status: string(p.Status), Name: p.Name, Description: p.Description,
		Translations: p.Translations, StartsAt: p.StartsAt, EndsAt: p.EndsAt, Priority: p.Priority,
		IsCombinable: p.IsCombinable, IsListed: p.IsListed, Audience: string(p.Audience), TierIDs: p.TierIDs,
		Scope: string(p.Scope), MinSpend: p.MinSpend, MinQuantity: p.MinQuantity, Reward: string(p.Reward),
		Percent: p.Percent, Amount: p.Amount, MaxDiscount: p.MaxDiscount, BuyQuantity: p.BuyQuantity,
		GetQuantity: p.GetQuantity, UsageLimit: p.UsageLimit, PerCustomerLimit: p.PerCustomerLimit,
		Used: p.Used, DiscountTotal: p.DiscountTotal, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

func (m *Promotion) ToEntity() entity.Promotion {
	return entity.Promotion{ID: m.ID, Kind: entity.PromotionKind(m.Kind), Status: entity.PromotionStatus(m.Status),
		Name: m.Name, Description: m.Description, Translations: m.Translations, StartsAt: m.StartsAt, EndsAt: m.EndsAt,
		Priority: m.Priority, IsCombinable: m.IsCombinable, IsListed: m.IsListed,
		Audience: entity.PromotionAudience(m.Audience), TierIDs: m.TierIDs, Scope: entity.PromotionScope(m.Scope),
		MinSpend: m.MinSpend, MinQuantity: m.MinQuantity, Reward: entity.PromotionReward(m.Reward), Percent: m.Percent,
		Amount: m.Amount, MaxDiscount: m.MaxDiscount, BuyQuantity: m.BuyQuantity, GetQuantity: m.GetQuantity,
		UsageLimit: m.UsageLimit, PerCustomerLimit: m.PerCustomerLimit, Used: m.Used, DiscountTotal: m.DiscountTotal,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

type PromotionVoucher struct {
	ID          string `gorm:"primaryKey"`
	PromotionID string
	Code        string
	UsageLimit  *int
	Used        int
	IsActive    bool
	CreatedAt   time.Time
}

func (PromotionVoucher) TableName() string { return "promotion_vouchers" }

func (m *PromotionVoucher) ToEntity() entity.PromotionCode {
	return entity.PromotionCode{ID: m.ID, PromotionID: m.PromotionID, Code: m.Code, UsageLimit: m.UsageLimit,
		Used: m.Used, IsActive: m.IsActive, CreatedAt: m.CreatedAt}
}

type OrderPromotion struct {
	ID               string `gorm:"primaryKey"`
	OrderID          string
	PromotionID      string
	VoucherID        *string
	Name             string
	Code             string
	Discount         decimal.Decimal
	ShippingDiscount decimal.Decimal
	ReleasedAt       *time.Time
	CreatedAt        time.Time
}

func (OrderPromotion) TableName() string { return "order_promotions" }

func (m *OrderPromotion) ToEntity() entity.OrderPromotion {
	return entity.OrderPromotion{ID: m.ID, OrderID: m.OrderID, PromotionID: m.PromotionID, VoucherID: m.VoucherID,
		Name: m.Name, Code: m.Code, Discount: m.Discount, ShippingDiscount: m.ShippingDiscount, ReleasedAt: m.ReleasedAt}
}
