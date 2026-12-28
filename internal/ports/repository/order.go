package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

type OrderRepository interface {
	// Create assigns the order's and its items' IDs and inserts both.
	Create(ctx context.Context, tx *gorm.DB, o *entity.Order) error
	// FindByNo loads the items and the latest payment; ErrRecordNotFound when missing.
	FindByNo(ctx context.Context, tx *gorm.DB, orderNo string) (*entity.Order, error)
	FindByIdempotencyKey(ctx context.Context, tx *gorm.DB, key string) (*entity.Order, error)
	// Lock locks the order row until tx ends and loads it with its items.
	Lock(ctx context.Context, tx *gorm.DB, id string) (*entity.Order, error)
	// SetStatus moves the order only if it is still in from (ok false otherwise),
	// stamping paid_at or cancelled_at when the new status calls for it.
	SetStatus(ctx context.Context, tx *gorm.DB, id string, from, to entity.OrderStatus, at time.Time) (ok bool, err error)
	MarkNeedsRefund(ctx context.Context, tx *gorm.DB, id string) error
	AddHistory(ctx context.Context, tx *gorm.DB, h *entity.OrderStatusHistory) error
	// ListByCustomer is newest first, with items; hasMore tells if a next page exists.
	ListByCustomer(ctx context.Context, f entity.CustomerOrderFilter) (orders []entity.Order, hasMore bool, err error)
	// CountByTab counts the customer's orders under every tab of entity.OrderTabs.
	CountByTab(ctx context.Context, customerID string) (map[entity.OrderTab]int, error)
	// DueForExpiry locks up to limit pending orders past their expiry, skipping
	// rows another worker holds.
	DueForExpiry(ctx context.Context, tx *gorm.DB, now time.Time, limit int) ([]string, error)
}

type PaymentRepository interface {
	// Create assigns p.ID.
	Create(ctx context.Context, tx *gorm.DB, p *entity.Payment) error
	// FindByInvoice locks the row when tx is given.
	FindByInvoice(ctx context.Context, tx *gorm.DB, provider, invoiceNo string) (*entity.Payment, error)
	CountForOrder(ctx context.Context, tx *gorm.DB, orderID string) (int64, error)
	Update(ctx context.Context, tx *gorm.DB, p *entity.Payment) error
	// ExpirePending marks the order's pending attempts expired.
	ExpirePending(ctx context.Context, tx *gorm.DB, orderID string, at time.Time) error
	// RecordNotification assigns n.ID.
	RecordNotification(ctx context.Context, n *entity.PaymentNotification) error
	FinishNotification(ctx context.Context, id string, at time.Time, errMsg string) error
}

// SettingsRepository keeps one JSON document per key.
type SettingsRepository interface {
	// Get decodes the value into dst; found is false when the key was never saved.
	Get(ctx context.Context, key string, dst any) (found bool, err error)
	Put(ctx context.Context, key string, value any) error
}
