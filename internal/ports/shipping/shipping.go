// Package shipping is the port for courier rate providers. Each brand
// (Biteship, RajaOngkir, ...) is one adapter; the built-in sandbox quotes
// made-up rates for testing. The store's own courier and pick-up do not go
// through a provider: they come from the shipping settings.
package shipping

import (
	"context"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

// Location is one end of a shipment. Adapters use what they understand:
// postal code, the village code (RFC 0007), or the map pin.
type Location struct {
	PostalCode string
	RegionCode string
	Latitude   *float64
	Longitude  *float64
}

type RateRequest struct {
	Origin      Location
	Destination Location
	WeightGram  int
	// Value is the goods' worth, for couriers that price insurance.
	Value decimal.Decimal
}

type Carrier interface {
	// Name is the adapter's id, e.g. "sandbox" or "biteship".
	Name() string
	// Couriers lists what the provider can quote, for the admin to choose from.
	Couriers() []entity.Courier
	// Rates quotes every courier service that can carry the shipment.
	Rates(ctx context.Context, req RateRequest) ([]entity.ShippingRate, error)
}
