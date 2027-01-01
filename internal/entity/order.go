package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// OrderStatus follows RFC 0004 §4.
type OrderStatus string

const (
	OrderPendingPayment OrderStatus = "PENDING_PAYMENT"
	OrderPaid           OrderStatus = "PAID"
	// OrderConfirmed is PAID for an order paid at the door (RFC 0023).
	OrderConfirmed  OrderStatus = "CONFIRMED"
	OrderProcessing OrderStatus = "PROCESSING"
	OrderShipped    OrderStatus = "SHIPPED"
	OrderDelivered  OrderStatus = "DELIVERED"
	OrderCompleted  OrderStatus = "COMPLETED"
	OrderExpired    OrderStatus = "EXPIRED"
	OrderCancelled  OrderStatus = "CANCELLED"
)

// Who moved an order to a status.
const (
	ActorSystem   = "system"
	ActorCustomer = "customer"
	ActorAdmin    = "admin"
	// ActorDriver is an admin acting on a delivery trip.
	ActorDriver = "driver"
)

// orderTransitions lists, for each status, where it may go and who may move it there.
var orderTransitions = map[OrderStatus]map[OrderStatus][]string{
	OrderPendingPayment: {
		OrderPaid:      {ActorSystem},
		OrderExpired:   {ActorSystem},
		OrderCancelled: {ActorCustomer, ActorAdmin},
	},
	OrderPaid: {
		OrderProcessing: {ActorAdmin},
		// Not being packed yet: the shopper may still cancel by themselves.
		OrderCancelled: {ActorCustomer, ActorAdmin},
	},
	OrderConfirmed: {
		OrderProcessing: {ActorAdmin},
		OrderCancelled:  {ActorCustomer, ActorAdmin},
	},
	OrderProcessing: {
		// The system: the booked courier collected it (RFC 0022 §4).
		OrderShipped: {ActorAdmin, ActorSystem, ActorDriver},
		// Only a pick-up order: the shopper collected it (see CanMove).
		OrderDelivered: {ActorAdmin},
		// The shopper can only ask for it (see CancelRequest).
		OrderCancelled: {ActorAdmin},
	},
	OrderShipped: {
		// The courier reports it (system); an admin may still do it by hand.
		// The shopper can confirm receipt only after that: the parcel is still on its way.
		OrderDelivered: {ActorSystem, ActorAdmin, ActorDriver},
		// Only one a driver brought back (see CanMove).
		OrderCancelled: {ActorAdmin},
	},
	// A payment that lands after expiry still fills the order if stock allows (RFC 0004 §5).
	OrderExpired:   {OrderPaid: {ActorSystem}},
	OrderDelivered: {OrderCompleted: {ActorSystem, ActorCustomer}},
}

// CanTransition reports whether actor may move an order from one status to another.
func CanTransition(from, to OrderStatus, actor string) bool {
	for _, a := range orderTransitions[from][to] {
		if a == actor {
			return true
		}
	}
	return false
}

// CanMove is CanTransition with the order's own rules: a pick-up order is
// never shipped, it goes from PROCESSING straight to DELIVERED (collected),
// and only a pick-up order may skip SHIPPED. An order on a driver's trip, or
// one to be paid at the door, leaves and arrives only with the driver.
func (o *Order) CanMove(to OrderStatus, actor string) bool {
	if !CanTransition(o.Status, to, actor) {
		return false
	}
	byHand := actor == ActorDriver || !o.OnTrip() && !o.Owes()
	switch {
	case to == OrderShipped:
		return !o.IsPickup() && byHand
	case o.Status == OrderProcessing && to == OrderDelivered:
		return o.IsPickup()
	case to == OrderDelivered:
		return byHand
	case o.Status == OrderShipped && to == OrderCancelled:
		return o.BroughtBack()
	}
	return true
}

// Owes: it is paid at the door and the money has not been received yet.
func (o *Order) Owes() bool { return o.COD && o.PaidAt == nil }

// TookStock: its goods left the shelf, as they do once it is paid or, to be paid
// at the door, confirmed.
func (o *Order) TookStock() bool {
	switch o.Status {
	case OrderConfirmed, OrderProcessing, OrderShipped:
		return true
	}
	return o.PaidAt != nil
}

// AwaitsPayment: a payment that arrives now pays for the order.
func (o *Order) AwaitsPayment() bool {
	switch o.Status {
	case OrderPendingPayment:
		return true
	case OrderConfirmed, OrderProcessing, OrderShipped:
		return o.Owes()
	}
	return false
}

// BillTotal is what its checkout asks in one payment. Orders paid at the door
// are paid one by one.
func (o *Order) BillTotal() decimal.Decimal {
	sum := o.Total
	if !o.COD {
		for _, s := range o.Siblings {
			sum = sum.Add(s.Total)
		}
	}
	return sum
}

// OnTrip: it is on a driver's trip that has not ended.
func (o *Order) OnTrip() bool { return o.Delivery != nil && o.Delivery.TripStatus.Open() }

// BroughtBack: a driver could not deliver it and is back.
func (o *Order) BroughtBack() bool {
	return o.Delivery != nil && o.Delivery.TripStatus == TripDone && o.Delivery.StopStatus == StopFailed
}

// Deliverable: it may be put on a driver's trip.
func (o *Order) Deliverable() bool {
	return o.CourierCode == CourierStore && (o.Status == OrderProcessing || o.Status == OrderShipped) &&
		!o.OnTrip() && !o.CancelWaiting()
}

// IsPickup: the shopper collects the order at the store.
func (o *Order) IsPickup() bool { return o.CourierCode == CourierPickup }

// Underway: the order goes ahead and its stock is taken. Its money has been
// received, unless it Owes.
func (s OrderStatus) Underway() bool {
	switch s {
	case OrderPaid, OrderConfirmed, OrderProcessing, OrderShipped, OrderDelivered, OrderCompleted:
		return true
	}
	return false
}

// HoldsReservation is true while the order's stock is reserved but not yet taken.
func (s OrderStatus) HoldsReservation() bool { return s == OrderPendingPayment }

// OrderAddress is the shipping address as it was when the order was placed.
type OrderAddress struct {
	RecipientName string   `json:"recipient_name"`
	Phone         string   `json:"phone"`
	AddressLine   string   `json:"address_line"`
	Village       string   `json:"village"`
	District      string   `json:"district"`
	City          string   `json:"city"`
	Province      string   `json:"province"`
	RegionCode    string   `json:"region_code"`
	PostalCode    string   `json:"postal_code"`
	Latitude      *float64 `json:"latitude,omitempty"`
	Longitude     *float64 `json:"longitude,omitempty"`
	Note          string   `json:"note,omitempty"`
}

// OrderAddressFrom snapshots a saved or checked address.
func OrderAddressFrom(a Address) OrderAddress {
	return OrderAddress{
		RecipientName: a.RecipientName, Phone: a.Phone, AddressLine: a.AddressLine,
		Village: a.Village, District: a.District, City: a.City, Province: a.Province,
		RegionCode: a.RegionCode, PostalCode: a.PostalCode,
		Latitude: a.Latitude, Longitude: a.Longitude, Note: a.Note,
	}
}

// Checkout is one bill (RFC 0027 §3): its goods may ship from several branches,
// each part an order of its own.
type Checkout struct {
	ID         string
	CustomerID *string
	// IdempotencyKey makes a repeated request find the orders it already made.
	IdempotencyKey string
	Total          decimal.Decimal
	ExpiresAt      time.Time
	CreatedAt      time.Time
}

// OrderBranch is where an order ships from.
type OrderBranch struct {
	ID   string
	Name string
	City string
	// Only is true while the store has no other: shoppers are not told then.
	Only bool
}

// Place is what shoppers call it.
func (b *OrderBranch) Place() string {
	if b.City != "" {
		return b.City
	}
	return b.Name
}

// OrderSibling is another order of the same checkout.
type OrderSibling struct {
	ID      string
	OrderNo string
	Status  OrderStatus
	Total   decimal.Decimal
	Place   string
}

type Order struct {
	ID          string
	CheckoutID  string
	BranchID    string
	OrderNo     string
	CustomerID  *string
	Status      OrderStatus
	ContactName string
	Email       string
	Phone       string
	// Address is nil for pick-up at the store.
	Address        *OrderAddress
	CourierCode    string
	CourierName    string
	CourierService string
	ServiceName    string
	ShippingEtd    string
	Subtotal       decimal.Decimal
	ShippingCost   decimal.Decimal
	Discount       decimal.Decimal
	// UniqueCode is the part of Discount that makes a bank transfer's amount
	// unlike any other (RFC 0030); not a promotion.
	UniqueCode      decimal.Decimal
	Total           decimal.Decimal
	TotalWeightGram int
	Note            string
	// NeedsRefund marks a payment that arrived after the order could no longer be filled.
	NeedsRefund bool
	// COD: the shopper chose to pay at the door.
	COD          bool
	ExpiresAt    time.Time
	PaidAt       *time.Time
	ProcessingAt *time.Time
	ShippedAt    *time.Time
	// DeliveredAt is also when a pick-up order was collected.
	DeliveredAt  *time.Time
	CompletedAt  *time.Time
	CancelledAt  *time.Time
	CancelReason string
	CreatedAt    time.Time
	UpdatedAt    time.Time

	Items []OrderItem
	// Branch it ships from.
	Branch *OrderBranch
	// Siblings are the other orders of its checkout, by id; not loaded in
	// lists or when locked.
	Siblings []OrderSibling
	// Shipment is set once the order is handed to the courier.
	Shipment *Shipment
	// ShippingProvider is the carrier the delivery was quoted by; empty for the
	// store's own courier, pick-up and orders older than this. Not loaded in lists.
	ShippingProvider string
	// ServiceGroup is one of ServiceGroups, likewise.
	ServiceGroup string
	// Booking is the latest courier asked for through the provider; not loaded in lists.
	Booking *ShipmentBooking
	// Delivery is its latest place on a driver's trip; not loaded in shoppers' lists.
	Delivery *OrderDelivery
	// Payment is the latest payment attempt, when loaded: it may pay for its
	// siblings too.
	Payment *Payment
	// CancelRequest is the shopper's wish to cancel while it was being packed.
	CancelRequest *CancelRequest
	// TransferReview: the store is checking its bank transfer (RFC 0030).
	TransferReview bool
	// RefundAccount is where its money goes back to, once known.
	RefundAccount *RefundBankAccount
	// Invoice is issued when the order is paid; not loaded in lists.
	Invoice *Invoice
	// History is every status change, oldest first, when loaded.
	History []OrderStatusHistory
	// Promotions are what it got off, already in Discount and ShippingCost; not
	// loaded in lists.
	Promotions []OrderPromotion
	// Money is what it received and gave back; only loaded for the admin.
	Money *OrderMoney
}

// Invoice is the numbered bill of a paid order. The order number is random and
// what the shopper quotes; this one runs in sequence for the books.
type Invoice struct {
	OrderID  string
	Number   string
	IssuedAt time.Time
}

// Cancel request statuses.
const (
	CancelPending  = "pending"
	CancelApproved = "approved"
	CancelRejected = "rejected"
)

// CancelRequest is a shopper asking to cancel an order that is already being
// packed: the store approves or refuses, once (RFC 0004 §4).
type CancelRequest struct {
	OrderID string
	Status  string
	Reason  string
	// Answer is why the store refused.
	Answer    string
	CreatedAt time.Time
	DecidedAt *time.Time
	DecidedBy *string
}

// CancelWaiting: the shopper asked to cancel and the store has not answered,
// so the order must not leave the store yet.
func (o *Order) CancelWaiting() bool {
	return o.CancelRequest != nil && o.CancelRequest.Status == CancelPending
}

// TrackedByStore: it is on its way with the store's own courier, so nobody but
// the admin can report its steps.
func (o *Order) TrackedByStore() bool {
	return o.Status == OrderShipped && !o.OnTrip() && o.Shipment != nil && o.Shipment.CourierCode == CourierStore
}

// OrderItem copies the product as it was sold, so later catalog edits do not change it.
type OrderItem struct {
	ID           string
	OrderID      string
	ProductID    string
	VariantID    string
	ProductName  string
	ProductSlug  string
	VariantLabel string
	SKU          string
	ImageURL     *string
	Price        decimal.Decimal
	Quantity     int
	WeightGram   int
	LineTotal    decimal.Decimal
	// FlashSaleItemID is the flash offer the item was sold under (RFC 0009 §3).
	FlashSaleItemID *string
	// CogsAmount is the cost of goods, set when the order is paid (RFC 0010 §7).
	CogsAmount *decimal.Decimal
	// Options and CompareAtPrice are input only: they go to the item's
	// ProductSnapshot when the order is placed.
	Options        map[string]string
	CompareAtPrice *decimal.Decimal
}

// ProductSnapshot is the product page as it was when an item was ordered.
type ProductSnapshot struct {
	// Product carries content only, with one variant holding the bought options.
	Product Product
	// CompareAtPrice was struck through beside the item's price.
	CompareAtPrice *decimal.Decimal
}

// HasFlashItems is whether any item was sold at a flash price.
func (o *Order) HasFlashItems() bool {
	for _, it := range o.Items {
		if it.FlashSaleItemID != nil {
			return true
		}
	}
	return false
}

// Shipment is the courier carrying an order and its tracking number (RFC 0004 §6).
type Shipment struct {
	ID          string
	OrderID     string
	CourierCode string
	CourierName string
	ServiceName string
	// TrackingNo may be empty for the store's own courier.
	TrackingNo string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// Events are the parcel's steps so far, newest first; not loaded in lists.
	Events []ShipmentEvent
}

// Steps of a parcel on its way. Its arrival is the order's DELIVERED.
const (
	ShipmentPickedUp       = "picked_up"
	ShipmentInTransit      = "in_transit"
	ShipmentOutForDelivery = "out_for_delivery"
	ShipmentDeliveryFailed = "delivery_failed"
)

func ValidShipmentStep(s string) bool {
	switch s {
	case ShipmentPickedUp, ShipmentInTransit, ShipmentOutForDelivery, ShipmentDeliveryFailed:
		return true
	}
	return false
}

// Who reported a step.
const (
	ShipmentFromCourier = "courier"
	// ShipmentFromAdmin: the store's own courier has nobody else to report it.
	ShipmentFromAdmin = "admin"
)

// ShipmentEvent is one step of a parcel between the store and the door.
type ShipmentEvent struct {
	OrderID string
	// TrackingNo is the number it was reported for.
	TrackingNo string
	Status     string
	Location   string
	Note       string
	Source     string
	AdminID    *string
	HappenedAt time.Time
}

type OrderStatusHistory struct {
	ID         string
	OrderID    string
	FromStatus *OrderStatus
	ToStatus   OrderStatus
	Actor      string
	ActorID    *string
	Note       string
	CreatedAt  time.Time
}

// Payment statuses.
const (
	PaymentPending = "pending"
	PaymentPaid    = "paid"
	PaymentFailed  = "failed"
	PaymentExpired = "expired"
)

// Payment is one attempt to pay an order at a provider. InvoiceNo is what the
// provider knows the attempt by; it is unique per attempt.
type Payment struct {
	ID         string
	CheckoutID string
	// Parts are what each order takes of Amount; an order that costs nothing
	// has none. Not loaded with an order.
	Parts       []PaymentPart
	Provider    string
	InvoiceNo   string
	ProviderRef *string
	Method      *string
	Amount      decimal.Decimal
	Status      string
	RedirectURL string
	// CodeKind and Code are what the store shows to pay with: a virtual account
	// number ("va") or the text of a QRIS code ("qris"). Empty when the shopper
	// pays at RedirectURL.
	CodeKind string
	Code     string
	// Transfer is set when it is sent to the store's own bank account.
	Transfer  *BankTransfer
	ExpiresAt time.Time
	PaidAt    *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

type PaymentPart struct {
	OrderID string
	Amount  decimal.Decimal
}

// PartOf is what an order takes of the payment; zero when it pays nothing for it.
func (p *Payment) PartOf(orderID string) decimal.Decimal {
	for _, x := range p.Parts {
		if x.OrderID == orderID {
			return x.Amount
		}
	}
	return decimal.Zero
}

// PaymentNotification is a provider callback kept as received, before it is trusted.
type PaymentNotification struct {
	ID             string
	Provider       string
	InvoiceNo      string
	Payload        []byte
	SignatureValid bool
	ProcessedAt    *time.Time
	Error          string
	CreatedAt      time.Time
}

// ShippingRate is one courier service's price for a shipment.
type ShippingRate struct {
	CourierCode string
	CourierName string
	ServiceCode string
	ServiceName string
	Price       decimal.Decimal
	// Etd is the delivery estimate as the courier gives it, e.g. "2-3" (days).
	Etd string
	// Group is one of ServiceGroups and Provider the carrier it came from; both
	// are empty for the store's own courier and pick-up.
	Group    string
	Provider string
}

// OrderTab groups statuses the way a shopper thinks of them: what they must
// do or wait for (RFC 0004 §5, "My orders").
type OrderTab string

const (
	TabAll       OrderTab = ""
	TabToPay     OrderTab = "to_pay"
	TabToShip    OrderTab = "to_ship"
	TabToReceive OrderTab = "to_receive"
	TabCompleted OrderTab = "completed"
	TabCancelled OrderTab = "cancelled"
)

// OrderTabs in the order a shopper sees them, without "all".
var OrderTabs = []OrderTab{TabToPay, TabToShip, TabToReceive, TabCompleted, TabCancelled}

var tabStatuses = map[OrderTab][]OrderStatus{
	TabToPay:     {OrderPendingPayment},
	TabToShip:    {OrderPaid, OrderConfirmed, OrderProcessing},
	TabToReceive: {OrderShipped, OrderDelivered},
	TabCompleted: {OrderCompleted},
	TabCancelled: {OrderCancelled, OrderExpired},
}

// Statuses of a tab; nil for all. ok is false for an unknown tab.
func (t OrderTab) Statuses() (statuses []OrderStatus, ok bool) {
	if t == TabAll {
		return nil, true
	}
	s, ok := tabStatuses[t]
	return s, ok
}

// TabOf is the tab an order with status s shows under.
func TabOf(s OrderStatus) OrderTab {
	for t, list := range tabStatuses {
		for _, x := range list {
			if x == s {
				return t
			}
		}
	}
	return TabAll
}

// CustomerOrderFilter narrows a shopper's own order list.
type CustomerOrderFilter struct {
	CustomerID string
	Tab        OrderTab
	// Query matches the order number or a product name, case-insensitively.
	Query string
	Page  int
	Limit int
}

// AdminOrderFilter narrows the admin's order list.
type AdminOrderFilter struct {
	// Statuses keeps orders in any of these; empty keeps all.
	Statuses []OrderStatus
	// NeedsRefund lists only orders flagged for a refund.
	NeedsRefund bool
	// CancelRequested lists only orders whose shopper waits for an answer.
	CancelRequested bool
	// TransferReview lists only orders whose transfer waits to be checked.
	TransferReview bool
	// CustomerID keeps one account's orders; empty keeps all.
	CustomerID string
	// Query matches the order number, contact name, email or phone; a number also
	// the amount of a bank transfer.
	Query string
	// From and To bound the creation time (To exclusive); zero for open.
	From, To time.Time
	Page     int
	Limit    int
}

// AdminOrderStatuses are the statuses the admin filters by, in workflow order.
var AdminOrderStatuses = []OrderStatus{
	OrderPendingPayment, OrderPaid, OrderConfirmed, OrderProcessing, OrderShipped, OrderDelivered,
	OrderCompleted, OrderCancelled, OrderExpired,
}

// ValidOrderStatus reports whether s is a known status.
func ValidOrderStatus(s OrderStatus) bool {
	for _, x := range AdminOrderStatuses {
		if x == s {
			return true
		}
	}
	return false
}
