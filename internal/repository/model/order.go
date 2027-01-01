package model

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

// OrderAddressJSON stores the address snapshot; NULL for pick-up.
type OrderAddressJSON struct{ *entity.OrderAddress }

func (a OrderAddressJSON) Value() (driver.Value, error) {
	if a.OrderAddress == nil {
		return nil, nil
	}
	b, err := json.Marshal(a.OrderAddress)
	return string(b), err
}

func (a *OrderAddressJSON) Scan(src any) error {
	if src == nil {
		a.OrderAddress = nil
		return nil
	}
	a.OrderAddress = &entity.OrderAddress{}
	return scanJSON(src, a.OrderAddress)
}

type Order struct {
	ID              string `gorm:"primaryKey"`
	CheckoutID      string
	BranchID        string
	OrderNo         string
	CustomerID      *string
	Status          string
	ContactName     string
	Email           string
	Phone           string
	ShippingAddress OrderAddressJSON
	CourierCode     string
	CourierName     string
	CourierService  string
	ServiceName     string
	ShippingEtd     string
	Subtotal        decimal.Decimal
	ShippingCost    decimal.Decimal
	Discount        decimal.Decimal
	UniqueCode      decimal.Decimal
	Total           decimal.Decimal
	TotalWeightGram int
	Note            string
	NeedsRefund     bool
	ExpiresAt       time.Time
	PaidAt          *time.Time
	ProcessingAt    *time.Time
	ShippedAt       *time.Time
	DeliveredAt     *time.Time
	CompletedAt     *time.Time
	CancelledAt     *time.Time
	CancelReason    string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (Order) TableName() string { return "orders" }

func ToOrderModel(o *entity.Order) *Order {
	return &Order{
		ID: o.ID, CheckoutID: o.CheckoutID, BranchID: o.BranchID, OrderNo: o.OrderNo, CustomerID: o.CustomerID,
		Status: string(o.Status), ContactName: o.ContactName, Email: o.Email, Phone: o.Phone,
		ShippingAddress: OrderAddressJSON{o.Address},
		CourierCode:     o.CourierCode, CourierName: o.CourierName, CourierService: o.CourierService,
		ServiceName: o.ServiceName, ShippingEtd: o.ShippingEtd,
		Subtotal: o.Subtotal, ShippingCost: o.ShippingCost, Discount: o.Discount, UniqueCode: o.UniqueCode, Total: o.Total,
		TotalWeightGram: o.TotalWeightGram, Note: o.Note,
		NeedsRefund: o.NeedsRefund, ExpiresAt: o.ExpiresAt, PaidAt: o.PaidAt, CancelledAt: o.CancelledAt,
	}
}

func (m *Order) ToEntity() *entity.Order {
	return &entity.Order{
		ID: m.ID, CheckoutID: m.CheckoutID, BranchID: m.BranchID, OrderNo: m.OrderNo, CustomerID: m.CustomerID,
		Status: entity.OrderStatus(m.Status), ContactName: m.ContactName, Email: m.Email, Phone: m.Phone,
		Address:     m.ShippingAddress.OrderAddress,
		CourierCode: m.CourierCode, CourierName: m.CourierName, CourierService: m.CourierService,
		ServiceName: m.ServiceName, ShippingEtd: m.ShippingEtd,
		Subtotal: m.Subtotal, ShippingCost: m.ShippingCost, Discount: m.Discount, UniqueCode: m.UniqueCode, Total: m.Total,
		TotalWeightGram: m.TotalWeightGram, Note: m.Note,
		NeedsRefund: m.NeedsRefund, ExpiresAt: m.ExpiresAt, PaidAt: m.PaidAt, ProcessingAt: m.ProcessingAt,
		ShippedAt: m.ShippedAt, DeliveredAt: m.DeliveredAt, CompletedAt: m.CompletedAt,
		CancelledAt: m.CancelledAt, CancelReason: m.CancelReason,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

type Invoice struct {
	OrderID  string `gorm:"primaryKey"`
	Number   string
	IssuedAt time.Time
}

func (Invoice) TableName() string { return "invoices" }

type OrderCancelRequest struct {
	OrderID   string `gorm:"primaryKey"`
	Status    string
	Reason    string
	Answer    string
	CreatedAt time.Time
	DecidedAt *time.Time
	DecidedBy *string
}

func (OrderCancelRequest) TableName() string { return "order_cancel_requests" }

func ToOrderCancelRequestModel(c *entity.CancelRequest) *OrderCancelRequest {
	return &OrderCancelRequest{OrderID: c.OrderID, Status: c.Status, Reason: c.Reason, Answer: c.Answer,
		CreatedAt: c.CreatedAt, DecidedAt: c.DecidedAt, DecidedBy: c.DecidedBy}
}

func (m *OrderCancelRequest) ToEntity() *entity.CancelRequest {
	return &entity.CancelRequest{OrderID: m.OrderID, Status: m.Status, Reason: m.Reason, Answer: m.Answer,
		CreatedAt: m.CreatedAt, DecidedAt: m.DecidedAt, DecidedBy: m.DecidedBy}
}

type OrderItem struct {
	ID           string `gorm:"primaryKey"`
	OrderID      string
	ProductID    string
	VariantID    string
	ProductName  string
	ProductSlug  string
	VariantLabel string
	SKU          string `gorm:"column:sku"`
	ImageURL     *string
	Price        decimal.Decimal
	Quantity     int
	WeightGram   int
	LineTotal    decimal.Decimal
	// FlashSaleItemID: column flash_sale_item_id.
	FlashSaleItemID *string
	// CogsAmount is set when the order is paid (RFC 0010 §7).
	CogsAmount *decimal.Decimal
}

func (OrderItem) TableName() string { return "order_items" }

func ToOrderItemModel(i *entity.OrderItem) *OrderItem {
	return &OrderItem{ID: i.ID, OrderID: i.OrderID, ProductID: i.ProductID, VariantID: i.VariantID,
		ProductName: i.ProductName, ProductSlug: i.ProductSlug, VariantLabel: i.VariantLabel, SKU: i.SKU,
		ImageURL: i.ImageURL, Price: i.Price, Quantity: i.Quantity, WeightGram: i.WeightGram, LineTotal: i.LineTotal,
		FlashSaleItemID: i.FlashSaleItemID, CogsAmount: i.CogsAmount}
}

func (m *OrderItem) ToEntity() entity.OrderItem {
	return entity.OrderItem{ID: m.ID, OrderID: m.OrderID, ProductID: m.ProductID, VariantID: m.VariantID,
		ProductName: m.ProductName, ProductSlug: m.ProductSlug, VariantLabel: m.VariantLabel, SKU: m.SKU,
		ImageURL: m.ImageURL, Price: m.Price, Quantity: m.Quantity, WeightGram: m.WeightGram, LineTotal: m.LineTotal,
		FlashSaleItemID: m.FlashSaleItemID, CogsAmount: m.CogsAmount}
}

type OrderItemSnapshot struct {
	OrderItemID    string `gorm:"primaryKey"`
	SnapshotID     string
	Options        JSONStringMap `gorm:"type:jsonb"`
	CompareAtPrice *decimal.Decimal
}

func (OrderItemSnapshot) TableName() string { return "order_item_snapshots" }

type OrderStatusHistory struct {
	ID         string `gorm:"primaryKey"`
	OrderID    string
	FromStatus *string
	ToStatus   string
	Actor      string
	ActorID    *string
	Note       string
	CreatedAt  time.Time
}

func (OrderStatusHistory) TableName() string { return "order_status_histories" }

func (m *OrderStatusHistory) ToEntity() entity.OrderStatusHistory {
	h := entity.OrderStatusHistory{ID: m.ID, OrderID: m.OrderID, ToStatus: entity.OrderStatus(m.ToStatus),
		Actor: m.Actor, ActorID: m.ActorID, Note: m.Note, CreatedAt: m.CreatedAt}
	if m.FromStatus != nil {
		from := entity.OrderStatus(*m.FromStatus)
		h.FromStatus = &from
	}
	return h
}

type Shipment struct {
	ID          string `gorm:"primaryKey"`
	OrderID     string
	CourierCode string
	CourierName string
	ServiceName string
	TrackingNo  string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Shipment) TableName() string { return "shipments" }

func (m *Shipment) ToEntity() *entity.Shipment {
	return &entity.Shipment{ID: m.ID, OrderID: m.OrderID, CourierCode: m.CourierCode, CourierName: m.CourierName,
		ServiceName: m.ServiceName, TrackingNo: m.TrackingNo, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

type ShipmentEvent struct {
	ID         string `gorm:"primaryKey"`
	OrderID    string
	TrackingNo string
	Status     string
	Location   string
	Note       string
	Source     string
	AdminID    *string
	HappenedAt time.Time
	CreatedAt  time.Time
}

func (ShipmentEvent) TableName() string { return "shipment_events" }

func (m *ShipmentEvent) ToEntity() entity.ShipmentEvent {
	return entity.ShipmentEvent{OrderID: m.OrderID, TrackingNo: m.TrackingNo, Status: m.Status, Location: m.Location,
		Note: m.Note, Source: m.Source, AdminID: m.AdminID, HappenedAt: m.HappenedAt}
}

type Checkout struct {
	ID             string `gorm:"primaryKey"`
	CustomerID     *string
	IdempotencyKey string
	Total          decimal.Decimal
	ExpiresAt      time.Time
	CreatedAt      time.Time
}

func (Checkout) TableName() string { return "checkouts" }

type PaymentOrder struct {
	PaymentID string `gorm:"primaryKey"`
	OrderID   string `gorm:"primaryKey"`
	Amount    decimal.Decimal
}

func (PaymentOrder) TableName() string { return "payment_orders" }

type Payment struct {
	ID          string `gorm:"primaryKey"`
	CheckoutID  string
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

func (Payment) TableName() string { return "payments" }

func ToPaymentModel(p *entity.Payment) *Payment {
	return &Payment{ID: p.ID, CheckoutID: p.CheckoutID, Provider: p.Provider, InvoiceNo: p.InvoiceNo,
		ProviderRef: p.ProviderRef, Method: p.Method, Amount: p.Amount, Status: p.Status,
		RedirectURL: p.RedirectURL, ExpiresAt: p.ExpiresAt, PaidAt: p.PaidAt,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

func (m *Payment) ToEntity() *entity.Payment {
	return &entity.Payment{ID: m.ID, CheckoutID: m.CheckoutID, Provider: m.Provider, InvoiceNo: m.InvoiceNo,
		ProviderRef: m.ProviderRef, Method: m.Method, Amount: m.Amount, Status: m.Status,
		RedirectURL: m.RedirectURL, ExpiresAt: m.ExpiresAt, PaidAt: m.PaidAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

type PaymentCode struct {
	PaymentID string `gorm:"primaryKey"`
	Kind      string
	Code      string
	CreatedAt time.Time
}

func (PaymentCode) TableName() string { return "payment_codes" }

// BankTransfer is the transfer of a payment; amounts as entity.BankTransfer.
type BankTransfer struct {
	PaymentID      string `gorm:"primaryKey"`
	OrderID        string
	CashAccountID  string
	BankName       string
	AccountNumber  string
	AccountHolder  string
	UniqueCode     int
	Amount         decimal.Decimal
	Status         string
	SenderName     string
	SubmittedAt    *time.Time
	RejectReason   string
	ReceivedAmount *decimal.Decimal
	DecidedBy      *string
	DecidedAt      *time.Time
	CreatedAt      time.Time
}

func (BankTransfer) TableName() string { return "bank_transfers" }

func ToBankTransferModel(paymentID string, t *entity.BankTransfer) *BankTransfer {
	return &BankTransfer{PaymentID: paymentID, OrderID: t.OrderID, CashAccountID: t.CashAccountID, BankName: t.BankName,
		AccountNumber: t.AccountNumber, AccountHolder: t.AccountHolder, UniqueCode: t.UniqueCode, Amount: t.Amount,
		Status: t.Status, SenderName: t.SenderName, SubmittedAt: t.SubmittedAt, RejectReason: t.RejectReason,
		ReceivedAmount: t.ReceivedAmount, DecidedBy: t.DecidedBy, DecidedAt: t.DecidedAt}
}

func (m *BankTransfer) ToEntity() *entity.BankTransfer {
	return &entity.BankTransfer{OrderID: m.OrderID, CashAccountID: m.CashAccountID, BankName: m.BankName,
		AccountNumber: m.AccountNumber, AccountHolder: m.AccountHolder, UniqueCode: m.UniqueCode, Amount: m.Amount,
		Status: m.Status, SenderName: m.SenderName, SubmittedAt: m.SubmittedAt, RejectReason: m.RejectReason,
		ReceivedAmount: m.ReceivedAmount, DecidedBy: m.DecidedBy, DecidedAt: m.DecidedAt}
}

type TransferProof struct {
	PaymentID   string `gorm:"primaryKey"`
	ContentType string
	Image       []byte
	CreatedAt   time.Time
}

func (TransferProof) TableName() string { return "transfer_proofs" }

type PaymentNotification struct {
	ID             string `gorm:"primaryKey"`
	Provider       string
	InvoiceNo      string
	Payload        string `gorm:"type:jsonb"`
	SignatureValid bool
	ProcessedAt    *time.Time
	Error          string
	CreatedAt      time.Time
}

func (PaymentNotification) TableName() string { return "payment_notifications" }

type StoreSetting struct {
	Key       string `gorm:"primaryKey"`
	Value     string `gorm:"type:jsonb"`
	UpdatedAt time.Time
}

func (StoreSetting) TableName() string { return "store_settings" }
