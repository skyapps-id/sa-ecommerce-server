package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// PromotionRepository keeps promotions and their codes (RFC 0018). Not found
// is gorm.ErrRecordNotFound.
type PromotionRepository interface {
	// List is newest first, without targets.
	List(ctx context.Context, f entity.PromotionFilter, now time.Time) (rows []entity.Promotion, hasMore bool, err error)
	Find(ctx context.Context, tx *gorm.DB, id string) (*entity.Promotion, error)
	// Lock is Find with the row locked until tx ends.
	Lock(ctx context.Context, tx *gorm.DB, id string) (*entity.Promotion, error)
	Create(ctx context.Context, tx *gorm.DB, p *entity.Promotion) error
	// Update writes everything but the status and the counters.
	Update(ctx context.Context, tx *gorm.DB, p *entity.Promotion) error
	SetStatus(ctx context.Context, tx *gorm.DB, id string, s entity.PromotionStatus) error
	Delete(ctx context.Context, tx *gorm.DB, id string) error
	// Names are those of p's categories, products and customers, by id.
	Names(ctx context.Context, p *entity.Promotion) (map[string]string, error)
	// HasOrders: some order used it, even one that fell through.
	HasOrders(ctx context.Context, tx *gorm.DB, id string) (bool, error)
	Orders(ctx context.Context, id string, page, limit int) (rows []entity.PromotionUse, hasMore bool, err error)

	Vouchers(ctx context.Context, promotionID, query string, page, limit int) (rows []entity.PromotionCode, hasMore bool, err error)
	FindVoucher(ctx context.Context, tx *gorm.DB, promotionID, id string) (*entity.PromotionCode, error)
	// AddVouchers skips codes that exist already and returns how many it added.
	AddVouchers(ctx context.Context, tx *gorm.DB, promotionID string, codes []string, usageLimit *int) (int, error)
	UpdateVoucher(ctx context.Context, v *entity.PromotionCode) error
	// DeleteVoucher is false when an order used the code.
	DeleteVoucher(ctx context.Context, id string) (bool, error)
	HasVouchers(ctx context.Context, tx *gorm.DB, promotionID string) (bool, error)
	SaveForCustomer(ctx context.Context, customerID, voucherID string) error

	// LiveAutos are the automatic promotions running at now, with targets.
	LiveAutos(ctx context.Context, tx *gorm.DB, now time.Time) ([]entity.Promotion, error)
	// ByCodes finds codes with their promotions, with targets; unknown ones are left out.
	ByCodes(ctx context.Context, tx *gorm.DB, codes []string) ([]entity.PromotionVoucherInput, error)
	// Offers are running voucher promotions with one usable code each: listed
	// ones and, for a customer, those given to them or saved by them.
	Offers(ctx context.Context, customerID string, now time.Time) ([]entity.PromotionVoucherInput, error)
	// CategoryPaths gives each product's category and every one above it.
	CategoryPaths(ctx context.Context, tx *gorm.DB, productIDs []string) (map[string][]string, error)
	// IsNewCustomer: no order but expired or cancelled ones.
	IsNewCustomer(ctx context.Context, tx *gorm.DB, customerID string) (bool, error)
	CustomerUsage(ctx context.Context, tx *gorm.DB, customerID string, promotionIDs []string) (map[string]int, error)

	// Claim counts one use, for what p says it gave; false when a limit was
	// reached or the promotion stopped meanwhile.
	Claim(ctx context.Context, tx *gorm.DB, customerID *string, p entity.OrderPromotion, now time.Time) (bool, error)
	// SaveUses stores what the order got of each promotion.
	SaveUses(ctx context.Context, tx *gorm.DB, o *entity.Order) error
	// Release gives back every use the order still holds.
	Release(ctx context.Context, tx *gorm.DB, o *entity.Order, now time.Time) error
	// Reclaim takes back what Release gave, whatever the limits.
	Reclaim(ctx context.Context, tx *gorm.DB, o *entity.Order) error
}
