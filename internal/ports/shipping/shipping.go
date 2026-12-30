// Package shipping is the port for courier rate providers. Each brand
// (Biteship, RajaOngkir, ...) is one adapter; the built-in sandbox quotes
// made-up rates and has a page that plays the courier, for testing. The store's own courier and pick-up do not go
// through a provider: they come from the shipping settings.
package shipping

import (
	"context"
	"errors"
	"net/http"
	"time"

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

// ErrInvalidSignature: the callback did not come from the provider.
var ErrInvalidSignature = errors.New("shipping: invalid notification signature")

// Event statuses, the same for every provider: these two, or a step of
// entity.ValidShipmentStep. What a provider reports beyond them is StatusOther.
const (
	StatusDelivered = "delivered"
	StatusOther     = "other"
)

// Event is a verified courier callback in the shape every adapter shares.
type Event struct {
	CourierCode string
	TrackingNo  string
	Status      string
	// Location is where the parcel was, e.g. "Gudang Bandung"; may be empty.
	Location string
	// Note is the courier's own remark, e.g. why delivery failed.
	Note string
	// At is when it happened by the courier's clock; zero when not told.
	At time.Time
}

// Notification is a callback exactly as it arrived.
type Notification struct {
	Header http.Header
	Body   []byte
}

type Carrier interface {
	// Name is the adapter's id, e.g. "sandbox" or "biteship".
	Name() string
	// Couriers lists what the provider can quote, for the admin to choose from.
	Couriers() []entity.Courier
	// Rates quotes every courier service that can carry the shipment.
	Rates(ctx context.Context, req RateRequest) ([]entity.ShippingRate, error)
	// ParseNotification verifies the callback (ErrInvalidSignature when it is
	// not authentic) and reads it. It must not trust anything unsigned.
	ParseNotification(ctx context.Context, n Notification) (*Event, error)
}
