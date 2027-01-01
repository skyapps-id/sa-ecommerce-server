package repository

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

type OrderRepository interface {
	// CreateCheckout assigns c.ID; its orders are created after it.
	CreateCheckout(ctx context.Context, tx *gorm.DB, c *entity.Checkout) error
	// CheckoutByKey finds the checkout an idempotency key made.
	CheckoutByKey(ctx context.Context, key string) (*entity.Checkout, error)
	// OfCheckout loads a checkout's orders, by id. With tx the checkout is locked,
	// then each order (RFC 0027 §5).
	OfCheckout(ctx context.Context, tx *gorm.DB, checkoutID string) ([]*entity.Order, error)
	// Create assigns the order's and its items' IDs and inserts both, with a
	// snapshot of each product; give a tx.
	Create(ctx context.Context, tx *gorm.DB, o *entity.Order) error
	// FindByNo loads the items and the latest payment; ErrRecordNotFound when missing.
	FindByNo(ctx context.Context, tx *gorm.DB, orderNo string) (*entity.Order, error)
	// NoByTracking is the order carried under a tracking number, one on its way
	// before older ones; an empty courierCode matches any. The store's own
	// courier is left out. ErrRecordNotFound when missing.
	NoByTracking(ctx context.Context, courierCode, trackingNo string) (string, error)
	// ItemSnapshot is the product as it was when the item was ordered;
	// ErrRecordNotFound for items ordered before snapshots were kept.
	ItemSnapshot(ctx context.Context, orderItemID string) (*entity.ProductSnapshot, error)
	// Lock locks the order until tx ends and loads it with its items. Its
	// checkout is locked first: whatever touches a payment or a promotion's
	// quota needs it, and one order of locks cannot deadlock.
	Lock(ctx context.Context, tx *gorm.DB, id string) (*entity.Order, error)
	// SetStatus moves the order only if it is still in from (ok false otherwise),
	// stamping the time of the new status (paid_at, shipped_at, ...).
	SetStatus(ctx context.Context, tx *gorm.DB, id string, from, to entity.OrderStatus, at time.Time) (ok bool, err error)
	// MarkPaid stamps paid_at on an order paid at the door; its status stays.
	MarkPaid(ctx context.Context, tx *gorm.DB, id string, at time.Time) error
	// LeaveTrip takes a cancelled order off a trip that has not started.
	LeaveTrip(ctx context.Context, tx *gorm.DB, id string) error
	SetCancelReason(ctx context.Context, tx *gorm.DB, id, reason string) error
	MarkNeedsRefund(ctx context.Context, tx *gorm.DB, id string) error
	ClearNeedsRefund(ctx context.Context, tx *gorm.DB, id string) error
	// SaveShipment inserts the order's shipment, or updates it when there is one; assigns s.ID.
	SaveShipment(ctx context.Context, tx *gorm.DB, s *entity.Shipment) error
	// AddShipmentEvent does nothing when the same step was reported before.
	AddShipmentEvent(ctx context.Context, tx *gorm.DB, e *entity.ShipmentEvent) error
	// MoveShipmentEvents keeps the steps so far when the courier gives the
	// parcel another number.
	MoveShipmentEvents(ctx context.Context, tx *gorm.DB, orderID, from, to string) error
	CreateInvoice(ctx context.Context, tx *gorm.DB, inv *entity.Invoice) error
	// SaveCancelRequest inserts the order's cancel request, or updates its answer.
	SaveCancelRequest(ctx context.Context, tx *gorm.DB, r *entity.CancelRequest) error
	// CountCancelRequests counts those waiting for an answer, up to limit.
	CountCancelRequests(ctx context.Context, limit int) (int, error)
	// CountTransferReviews counts orders whose bank transfer waits to be checked, up to limit.
	CountTransferReviews(ctx context.Context, limit int) (int, error)
	// SetUniqueCode replaces the part of the order's discount that is a
	// transfer's unique code; its total and its checkout's follow.
	SetUniqueCode(ctx context.Context, tx *gorm.DB, id string, code decimal.Decimal) error
	// ExtendExpiry gives the unpaid orders of a checkout until then to be paid.
	ExtendExpiry(ctx context.Context, tx *gorm.DB, checkoutID string, until time.Time) error
	// SaveRefundAccount inserts or replaces where the order's refund goes.
	SaveRefundAccount(ctx context.Context, tx *gorm.DB, a *entity.RefundBankAccount) error
	// ListRefunds is newest first: orders waiting for a refund and refunds made.
	ListRefunds(ctx context.Context, f entity.RefundFilter) (rows []entity.RefundRow, hasMore bool, err error)
	// ForTrips loads orders by id, with items, for a driver's trip.
	ForTrips(ctx context.Context, ids []string) (map[string]*entity.Order, error)
	// Head loads only the order's own row.
	Head(ctx context.Context, id string) (*entity.Order, error)
	AddHistory(ctx context.Context, tx *gorm.DB, h *entity.OrderStatusHistory) error
	// ListByCustomer is newest first, with items; hasMore tells if a next page exists.
	ListByCustomer(ctx context.Context, f entity.CustomerOrderFilter) (orders []entity.Order, hasMore bool, err error)
	// CountByTab counts the customer's orders under every tab of entity.OrderTabs;
	// only those matching query when it is not empty, as ListByCustomer does.
	CountByTab(ctx context.Context, customerID, query string) (map[entity.OrderTab]int, error)
	// ListAdmin is newest first, with items; hasMore tells if a next page exists.
	ListAdmin(ctx context.Context, f entity.AdminOrderFilter) (orders []entity.Order, hasMore bool, err error)
	// CountByStatus counts every order by status, and those that need a refund.
	CountByStatus(ctx context.Context) (counts map[entity.OrderStatus]int, needsRefund int, err error)
	// DueForCompletion is the order delivered longest ago, before the given
	// time, passing over those in skip; "" is none. Only its checkout is locked,
	// and those another worker holds are passed over.
	DueForCompletion(ctx context.Context, tx *gorm.DB, deliveredBefore time.Time, skip []string) (string, error)
	// DueForExpiry is the checkout whose orders are longest past their expiry
	// without a payment, found and locked in the same way.
	DueForExpiry(ctx context.Context, tx *gorm.DB, now time.Time, skip []string) (string, error)
}

type PaymentRepository interface {
	// TakenTransfers are the amounts between from and to that transfers to the
	// account wait for, or did after since. It holds the account until tx ends.
	TakenTransfers(ctx context.Context, tx *gorm.DB, accountID string, from, to decimal.Decimal, since time.Time) (map[string]bool, error)
	// SaveTransfer stores a transfer's progress with its payment's amount, parts and deadline.
	SaveTransfer(ctx context.Context, tx *gorm.DB, p *entity.Payment) error
	SaveTransferProof(ctx context.Context, tx *gorm.DB, paymentID, contentType string, image []byte) error
	TransferProof(ctx context.Context, paymentID string) (contentType string, image []byte, err error)
	// Create assigns p.ID and saves p.Parts, which add up to p.Amount, and
	// p.Code; give a tx when there is one.
	Create(ctx context.Context, tx *gorm.DB, p *entity.Payment) error
	// InvoiceByCode is the newest attempt paid with this virtual account number or QRIS text.
	InvoiceByCode(ctx context.Context, provider, code string) (string, error)
	// FindByInvoice loads the parts too; it locks the payment when tx is given.
	FindByInvoice(ctx context.Context, tx *gorm.DB, provider, invoiceNo string) (*entity.Payment, error)
	CountForCheckout(ctx context.Context, tx *gorm.DB, checkoutID string) (int64, error)
	Update(ctx context.Context, tx *gorm.DB, p *entity.Payment) error
	// ExpirePending marks the pending attempts that pay for the order expired.
	ExpirePending(ctx context.Context, tx *gorm.DB, orderID string, at time.Time) error
	// RecordNotification assigns n.ID.
	RecordNotification(ctx context.Context, n *entity.PaymentNotification) error
	FinishNotification(ctx context.Context, id string, at time.Time, errMsg string) error
	// Unsettled lists attempts created in the given time that are not paid and
	// expired no longer ago than expiredAfter, newest first. One replaced by
	// another method is expired too, and can still be paid at the gateway.
	Unsettled(ctx context.Context, provider string, createdAfter, createdBefore, expiredAfter time.Time, limit int) ([]entity.Payment, error)
}

// BookingRepository keeps the couriers asked for (RFC 0022 §4). Changes are
// made with the order locked.
type BookingRepository interface {
	// Create assigns b.ID.
	Create(ctx context.Context, tx *gorm.DB, b *entity.ShipmentBooking) error
	Update(ctx context.Context, tx *gorm.DB, b *entity.ShipmentBooking) error
	CountForOrder(ctx context.Context, tx *gorm.DB, orderID string) (int64, error)
	// Find goes by the provider's id, else by the store's reference, else by
	// tracking number; empty ones are skipped. ErrRecordNotFound when missing.
	Find(ctx context.Context, provider, ref, reference, trackingNo string) (*entity.ShipmentBooking, error)
	// ClaimOpen takes booked and collected parcels not asked about since
	// checkedBefore, and marks them asked about now.
	ClaimOpen(ctx context.Context, provider string, checkedBefore, createdAfter time.Time, limit int) ([]entity.ShipmentBooking, error)
}

// SettingsRepository keeps one JSON document per key.
type SettingsRepository interface {
	// Get decodes the value into dst; found is false when the key was never saved.
	Get(ctx context.Context, key string, dst any) (found bool, err error)
	Put(ctx context.Context, key string, value any) error
}
