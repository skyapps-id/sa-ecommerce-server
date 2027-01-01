package usecase

import (
	"context"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/shipping"
)

// OrderAccess is who asks for an order: the customer who placed it, or
// anyone holding the order's access token (a guest).
type OrderAccess struct {
	CustomerID string
	Token      string
}

// Destination is where the shopper wants the order: a saved address
// (AddressID, signed in only) or an address typed at checkout.
type Destination struct {
	AddressID string
	Address   *entity.Address
}

// QuoteGroup is what one branch ships: it becomes one order (RFC 0027 §3).
type QuoteGroup struct {
	Branch     entity.Branch
	Lines      []entity.CartLine
	Subtotal   decimal.Decimal
	WeightGram int
	Options    []entity.ShippingRate
	// Selected is the shopper's choice, or the first one that fits; nil when
	// there are no options.
	Selected *entity.ShippingRate
	// Pickup is nil when the branch does not offer it.
	Pickup *entity.StorePickup
	COD    entity.CODSettings
}

type ShippingQuote struct {
	Subtotal   decimal.Decimal
	WeightGram int
	// Groups are one per branch that ships; nearly always one.
	Groups []QuoteGroup
	// Promotions prices the cart for the deliveries chosen.
	Promotions *entity.PromotionCart
	// SignedIn says, with each group's COD, whether paying at the door may be offered.
	SignedIn bool
}

// Price is the cart's price if group i is brought by rate and the others as
// selected; i < 0 prices the selection. fee is what the couriers ask in all.
func (q *ShippingQuote) Price(i int, rate *entity.ShippingRate) (p entity.PromotionPricing, fee, total decimal.Decimal) {
	known := false
	for k := range q.Groups {
		r := q.Groups[k].Selected
		if k == i {
			r = rate
		}
		if r != nil {
			known, fee = true, fee.Add(r.Price)
		}
	}
	if known {
		p = q.Promotions.Price(&fee)
	} else {
		p = q.Promotions.Price(nil)
	}
	return p, fee, q.Subtotal.Add(fee).Sub(p.Discount).Sub(p.ShippingDiscount)
}

// Totals is what each group's order costs with the deliveries of Price.
func (q *ShippingQuote) Totals(i int, rate *entity.ShippingRate) []decimal.Decimal {
	p, _, _ := q.Price(i, rate)
	parts := make([]entity.PromotionPart, len(q.Groups))
	for k := range q.Groups {
		g := &q.Groups[k]
		r := g.Selected
		if k == i {
			r = rate
		}
		if r != nil {
			parts[k].Shipping = r.Price
		}
		for _, l := range g.Lines {
			parts[k].VariantIDs = append(parts[k].VariantIDs, l.Variant.ID)
		}
	}
	out := make([]decimal.Decimal, len(parts))
	for k, own := range p.Split(parts) {
		out[k] = q.Groups[k].Subtotal.Add(parts[k].Shipping).Sub(own.Discount).Sub(own.ShippingDiscount)
	}
	return out
}

// CODFor is whether the checkout may be paid at the door when group i is
// brought by rate: every order that costs something must allow it.
func (q *ShippingQuote) CODFor(i int, rate *entity.ShippingRate) bool {
	for k, total := range q.Totals(i, rate) {
		g := &q.Groups[k]
		r := g.Selected
		if k == i {
			r = rate
		}
		if r == nil || total.IsPositive() && (r.CourierCode != entity.CourierStore || !g.COD.Allows(q.SignedIn, total)) {
			return false
		}
	}
	return true
}

// ShipmentChoice is how the shopper wants what a branch ships.
type ShipmentChoice struct {
	BranchID    string
	CourierCode string
	ServiceCode string
}

type CheckoutInput struct {
	Owner       CartOwner
	ContactName string
	Email       string
	Phone       string
	// Destination is the one that was quoted; pick-up does not need any.
	Destination *Destination
	// Shipments has one choice per group of the quote; BRANCH_CHANGED when the
	// cart now ships from other branches.
	Shipments []ShipmentChoice
	// ExpectedTotal is the total the shopper saw; PRICE_CHANGED when it differs.
	ExpectedTotal  decimal.Decimal
	Note           string
	IdempotencyKey string
	// Locale picks the language of the page the shopper returns to after paying.
	Locale string
	// PaymentMethod is one of PaymentOptions; empty leaves the choice for the order page.
	PaymentMethod string
	// VoucherCodes the shopper entered; those that do not apply are left out,
	// ExpectedTotal guards the result.
	VoucherCodes []string
}

// PlacedOrder: RedirectURL is empty when the order page has what the shopper
// needs: a code to pay with, or the choice of a method (none chosen, or the
// provider could not be reached).
type PlacedOrder struct {
	// Order is one to show, Orders are all of the checkout.
	Order  *entity.Order
	Orders []*entity.Order
	// AccessToken opens each of them.
	AccessToken string
	RedirectURL string
}

// ShipInput is what the admin types when handing an order to the courier.
type ShipInput struct {
	// TrackingNo is required unless the store's own courier delivers.
	TrackingNo string
	Note       string
}

// TrackInput is a step of a parcel the store's own courier carries.
type TrackInput struct {
	Status   string
	Location string
	Note     string
}

type AdminCancelInput struct {
	Reason string
	// Restock puts a paid order's items back on hand.
	Restock bool
}

type AdminOrderList struct {
	Orders  []entity.Order
	HasMore bool
	// Counts has every status, whatever the filter.
	Counts      map[entity.OrderStatus]int
	NeedsRefund int
	// CancelRequests waiting for an answer, at most 100.
	CancelRequests int
	// TransferReviews are bank transfers to check, at most 100.
	TransferReviews int
}

// OrderEvents tells who watches an order that something about it changed.
type OrderEvents interface {
	// Watch delivers a signal after every change to the order; changes in quick
	// succession may share one. The channel closes when the server stops. Call
	// stop when done.
	Watch(orderID string) (changes <-chan struct{}, stop func())
	// WatchAll delivers the id of every order that changed; "" means some were
	// missed, look at everything again.
	WatchAll() (ids <-chan string, stop func())
}

// RefundAccountInput is where a refund goes: a saved account, or one typed in.
type RefundAccountInput struct {
	BankAccountID string
	BankCode      string
	AccountNumber string
	AccountHolder string
	// Save keeps a typed account with the signed-in customer.
	Save bool
}

type CancelInput struct {
	Reason string
	// RefundAccount is required once the order is paid.
	RefundAccount *RefundAccountInput
}

// OrderedItem is one bought item beside what its product is today.
type OrderedItem struct {
	Order *entity.Order
	Item  entity.OrderItem
	// Snapshot is nil for items ordered before snapshots were kept.
	Snapshot *entity.ProductSnapshot
	// Live is the product as the store shows it now; nil when it is no longer sold.
	Live *entity.Product
}

type OrderUsecase interface {
	OrderTransfers
	// Quote prices the cart's delivery options to a destination (nil: pick-up
	// only), with the deliveries chosen so far.
	Quote(ctx context.Context, owner CartOwner, dest *Destination, voucherCodes []string, choices []ShipmentChoice) (*ShippingQuote, error)
	// Place turns the cart into an order per branch that ships, reserving its stock, and starts a payment.
	// The same IdempotencyKey returns the same order.
	Place(ctx context.Context, in CheckoutInput) (*PlacedOrder, error)
	Get(ctx context.Context, orderNo string, access OrderAccess) (*entity.Order, error)
	// OrderedItem is the order's item of a variant, as it was bought.
	OrderedItem(ctx context.Context, orderNo string, access OrderAccess, variantID string) (*OrderedItem, error)
	// AccessToken is the token that opens an order and the others of its checkout, for links to a guest's order.
	AccessToken(order *entity.Order) string
	// ListMine lists a customer's orders under a tab, newest first, with the count of every tab.
	ListMine(ctx context.Context, f entity.CustomerOrderFilter) (orders []entity.Order, hasMore bool, counts map[entity.OrderTab]int, err error)
	// Watch checks access, then follows the order's changes (see OrderEvents).
	Watch(ctx context.Context, orderNo string, access OrderAccess) (changes <-chan struct{}, stop func(), err error)
	// Cancel is the shopper's: an unpaid order is cancelled at once, and so is a
	// paid one the store has not started on (its money must go back). While it
	// is being packed this only asks: the order gets a pending CancelRequest.
	// The reason and a refund account are required once the order is paid.
	Cancel(ctx context.Context, orderNo string, access OrderAccess, in CancelInput) (*entity.Order, error)
	// SetRefundAccount says where a pending refund goes, or corrects it until it is sent.
	SetRefundAccount(ctx context.Context, orderNo string, access OrderAccess, in RefundAccountInput) (*entity.Order, error)
	// Pay returns the open payment attempt, starting a new one when there is
	// none or the shopper picked another method (empty: keep the current one).
	Pay(ctx context.Context, orderNo string, access OrderAccess, method, locale string) (*entity.Payment, error)

	// PaymentOptions is what the shopper picks from now.
	PaymentOptions(ctx context.Context) payment.Options
	// HandlePaymentNotification verifies and applies a gateway callback; the
	// same callback may arrive more than once.
	HandlePaymentNotification(ctx context.Context, provider string, n payment.Notification) error
	// FindPayment is for the sandbox payment page.
	FindPayment(ctx context.Context, provider, invoiceNo string) (*entity.Order, *entity.Payment, error)
	// FindPaymentByCode is for the sandbox simulator: a virtual account number or QRIS text.
	FindPaymentByCode(ctx context.Context, provider, code string) (*entity.Order, *entity.Payment, error)

	// HandleShippingNotification verifies and applies a courier callback: a
	// delivered parcel makes its order DELIVERED. Repeats change nothing.
	HandleShippingNotification(ctx context.Context, provider string, n shipping.Notification) error
	// FindByTracking is for the sandbox courier simulator.
	FindByTracking(ctx context.Context, provider, trackingNo string) (*entity.Order, error)

	// Complete is the shopper confirming receipt of a shipped or delivered order.
	Complete(ctx context.Context, orderNo string, access OrderAccess) (*entity.Order, error)

	// Admin (RFC 0004 §4, M5)
	AdminList(ctx context.Context, f entity.AdminOrderFilter) (*AdminOrderList, error)
	AdminGet(ctx context.Context, orderNo string) (*entity.Order, error)
	// Process: PAID → PROCESSING (packing).
	Process(ctx context.Context, orderNo, adminID string) (*entity.Order, error)
	// Ship: PROCESSING → SHIPPED with the tracking number; not for pick-up.
	Ship(ctx context.Context, orderNo, adminID string, in ShipInput) (*entity.Order, error)
	// UpdateTracking corrects the tracking number while the order is shipped.
	UpdateTracking(ctx context.Context, orderNo, adminID, trackingNo string) (*entity.Order, error)
	// Track adds a step of a parcel the store's own courier is carrying.
	Track(ctx context.Context, orderNo, adminID string, in TrackInput) (*entity.Order, error)
	// Deliver: SHIPPED → DELIVERED, or a pick-up order collected (PROCESSING → DELIVERED).
	Deliver(ctx context.Context, orderNo, adminID string) (*entity.Order, error)
	// BookCourier asks the provider's courier to collect a packed order. When
	// the provider does not answer, calling it again finds out without booking twice.
	BookCourier(ctx context.Context, orderNo, adminID string) (*entity.Order, error)
	// CancelCourier calls the courier off before the parcel is collected.
	CancelCourier(ctx context.Context, orderNo, adminID, reason string) (*entity.Order, error)
	// RefreshCourier asks the provider what happened to the parcel.
	RefreshCourier(ctx context.Context, orderNo string) (*entity.Order, error)
	// CourierBookable: BookCourier may be used on the order.
	CourierBookable(o *entity.Order) bool
	// AdminCancel cancels an unpaid order (stock released) or a paid one
	// (flagged for a refund, stock back on hand if asked).
	AdminCancel(ctx context.Context, orderNo, adminID string, in AdminCancelInput) (*entity.Order, error)
	// ApproveCancel cancels the order as its shopper asked; restock puts the items back on hand.
	ApproveCancel(ctx context.Context, orderNo, adminID string, restock bool) (*entity.Order, error)
	// RejectCancel refuses, telling the shopper why; the order goes on.
	RejectCancel(ctx context.Context, orderNo, adminID, answer string) (*entity.Order, error)
	// RefundDone books the money that went back (RFC 0012 §6) and clears the refund flag.
	RefundDone(ctx context.Context, orderNo, adminID string, in entity.OrderRefundInput) (*entity.Order, error)
	AdminSetRefundAccount(ctx context.Context, orderNo, adminID string, in RefundAccountInput) (*entity.Order, error)
	// RejectRefundAccount asks the shopper for another account, telling them why.
	RejectRefundAccount(ctx context.Context, orderNo, adminID, reason string) (*entity.Order, error)
	// Refunds lists refunds in any of the statuses; empty lists all.
	Refunds(ctx context.Context, f entity.RefundFilter) (rows []entity.RefundRow, hasMore bool, err error)
	// WatchAll follows every order's changes (see OrderEvents).
	WatchAll() (ids <-chan string, stop func())
	// Peek loads only the order's own row, for a line about it.
	Peek(ctx context.Context, orderID string) (*entity.Order, error)

	// CheckPayments asks the gateway about unpaid attempts whose callback may
	// be lost, and CheckCouriers the courier about parcels; both return how many
	// they asked about (RFC 0022).
	CheckPayments(ctx context.Context) (int, error)
	CheckCouriers(ctx context.Context) (int, error)

	// CompleteDue completes orders delivered longer than the waiting period ago.
	CompleteDue(ctx context.Context) (int, error)
	// ExpireDue moves unpaid orders past their deadline to EXPIRED and
	// releases their stock; it returns how many it expired. One that fails does
	// not stop the others: err tells about it, and the next run tries again.
	ExpireDue(ctx context.Context) (int, error)
}
