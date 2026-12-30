package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

type ShipmentBooking struct {
	ID          string `gorm:"primaryKey"`
	OrderID     string
	Provider    string
	Reference   string
	ProviderRef string
	Status      string
	TrackingNo  string
	Price       decimal.Decimal
	PickupAt    *time.Time
	TrackURL    string
	Error       string
	CreatedBy   *string
	CheckedAt   time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (m *ShipmentBooking) ToEntity() *entity.ShipmentBooking {
	return &entity.ShipmentBooking{ID: m.ID, OrderID: m.OrderID, Provider: m.Provider, Reference: m.Reference,
		ProviderRef: m.ProviderRef, Status: m.Status, TrackingNo: m.TrackingNo, Price: m.Price, PickupAt: m.PickupAt,
		TrackURL: m.TrackURL, Error: m.Error, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// OrderShippingProvider is the carrier an order's delivery was quoted by.
type OrderShippingProvider struct {
	OrderID      string `gorm:"primaryKey"`
	Provider     string
	ServiceGroup string
}

func (OrderShippingProvider) TableName() string { return "order_shipping_providers" }
