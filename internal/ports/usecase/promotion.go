package usecase

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// PromotionInput is a promotion as the admin fills it in.
type PromotionInput struct {
	entity.Promotion
	// Activate starts a new promotion at once instead of keeping it a draft.
	Activate bool
	// Code is the first code of a new voucher promotion.
	Code string
}

// VoucherCodesInput adds codes: Code for one, or Count random ones after Prefix.
type VoucherCodesInput struct {
	Code       string
	Count      int
	Prefix     string
	UsageLimit *int
}

type PromotionAction string

const (
	PromotionActivate PromotionAction = "activate"
	PromotionPause    PromotionAction = "pause"
	PromotionEnd      PromotionAction = "end"
)

// PromotionCartInput is a cart to price.
type PromotionCartInput struct {
	CustomerID string
	Lines      []entity.CartLine
	Codes      []string
	// WithOffers also loads the vouchers the shopper could pick.
	WithOffers bool
	// Before is the same cart priced a moment ago: its tier is used again, so
	// a transaction does not wait for a second connection.
	Before *entity.PromotionCart
}

// OrderPromotions is what the cart and the order flow need.
type OrderPromotions interface {
	Cart(ctx context.Context, tx *gorm.DB, in PromotionCartInput) (*entity.PromotionCart, error)
	// Claim takes one use of each promotion of a checkout, however many of its
	// orders have a part of it; do it last, the rows are shared by every order.
	// PROMOTION_USED_UP when one ran out.
	Claim(ctx context.Context, tx *gorm.DB, orders []*entity.Order) error
	// Release gives back an order's part when it falls through; the use itself
	// comes back with the last order that had one (RFC 0027 §3). Again changes
	// nothing. The checkout must be locked.
	Release(ctx context.Context, tx *gorm.DB, o *entity.Order) error
	// Reclaim: the order was paid after it expired and is filled after all.
	Reclaim(ctx context.Context, tx *gorm.DB, o *entity.Order) error
}

type PromotionUsecase interface {
	OrderPromotions

	List(ctx context.Context, f entity.PromotionFilter) (rows []entity.Promotion, hasMore bool, err error)
	Get(ctx context.Context, id string) (*entity.Promotion, error)
	Create(ctx context.Context, in PromotionInput) (*entity.Promotion, error)
	Update(ctx context.Context, id string, in PromotionInput) (*entity.Promotion, error)
	SetStatus(ctx context.Context, id string, a PromotionAction) (*entity.Promotion, error)
	Delete(ctx context.Context, id string) error
	Orders(ctx context.Context, id string, page, limit int) (rows []entity.PromotionUse, hasMore bool, err error)

	Vouchers(ctx context.Context, id, query string, page, limit int) (rows []entity.PromotionCode, hasMore bool, err error)
	// AddVouchers returns how many codes were added.
	AddVouchers(ctx context.Context, id string, in VoucherCodesInput) (int, error)
	UpdateVoucher(ctx context.Context, id, voucherID string, usageLimit *int, active bool) (*entity.PromotionCode, error)
	DeleteVoucher(ctx context.Context, id, voucherID string) error

	// Public is what the store shows: automatic promotions and listed vouchers,
	// only those that cover productID when it is set. customerID may be empty.
	Public(ctx context.Context, customerID, productID string) ([]entity.PromotionVoucherInput, error)
	// Mine are the automatic promotions and vouchers a customer can use.
	Mine(ctx context.Context, customerID string) ([]entity.PromotionVoucherInput, error)
	// SaveCode keeps a usable code in the customer's vouchers.
	SaveCode(ctx context.Context, customerID, code string) error
}
