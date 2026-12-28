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
	OrderProcessing     OrderStatus = "PROCESSING"
	OrderShipped        OrderStatus = "SHIPPED"
	OrderDelivered      OrderStatus = "DELIVERED"
	OrderCompleted      OrderStatus = "COMPLETED"
	OrderExpired        OrderStatus = "EXPIRED"
	OrderCancelled      OrderStatus = "CANCELLED"
)

// Who moved an order to a status.
const (
	ActorSystem   = "system"
	ActorCustomer = "customer"
	ActorAdmin    = "admin"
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
		OrderCancelled:  {ActorAdmin},
	},
	OrderProcessing: {
		OrderShipped:   {ActorAdmin},
		OrderCancelled: {ActorAdmin},
	},
	OrderShipped: {OrderDelivered: {ActorAdmin}},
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

type Order struct {
	ID          string
	OrderNo     string
	CustomerID  *string
	Status      OrderStatus
	ContactName string
	Email       string
	Phone       string
	// Address is nil for pick-up at the store.
	Address         *OrderAddress
	CourierCode     string
	CourierName     string
	CourierService  string
	ServiceName     string
	ShippingEtd     string
	Subtotal        decimal.Decimal
	ShippingCost    decimal.Decimal
	Discount        decimal.Decimal
	Total           decimal.Decimal
	TotalWeightGram int
	Note            string
	IdempotencyKey  string
	// NeedsRefund marks a payment that arrived after the order could no longer be filled.
	NeedsRefund bool
	ExpiresAt   time.Time
	PaidAt      *time.Time
	CancelledAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time

	Items []OrderItem
	// Payment is the latest payment attempt, when loaded.
	Payment *Payment
	// History is every status change, oldest first, when loaded.
	History []OrderStatusHistory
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
	ID          string
	OrderID     string
	Provider    string
	InvoiceNo   string
	ProviderRef *string
	Method      *string
	Amount      decimal.Decimal
	Status      string
	RedirectURL string
	ExpiresAt   time.Time
	PaidAt      *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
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
}

// Order stock movement reasons (RFC 0004 §2).
const (
	StockReasonOrderReserve = "order_reserve"
	StockReasonOrderCommit  = "order_commit"
	StockReasonOrderRelease = "order_release"
	StockRefOrder           = "order"
)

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
	TabToShip:    {OrderPaid, OrderProcessing},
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
