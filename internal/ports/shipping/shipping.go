// Package shipping is the port for courier providers. Each brand (Biteship,
// KiriminAja, ...) is one adapter; the built-in sandbox quotes made-up rates
// and has a page that plays the courier, for testing. The store's own courier
// and pick-up do not go through a provider: they come from the shipping settings.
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
// postal code, the village (RFC 0007) by code or by name, or the map pin.
type Location struct {
	PostalCode string
	RegionCode string
	Village    string
	District   string
	City       string
	Province   string
	Latitude   *float64
	Longitude  *float64
}

type RateRequest struct {
	Origin      Location
	Destination Location
	WeightGram  int
	// Value is the goods' worth, for couriers that price insurance.
	Value decimal.Decimal
	// Couriers are the ones wanted; empty for all.
	Couriers []string
}

// ErrInvalidSignature: the callback did not come from the provider.
var ErrInvalidSignature = errors.New("shipping: invalid notification signature")

// Event statuses, the same for every provider: these, or a step of
// entity.ValidShipmentStep. What a provider reports beyond them is StatusOther.
const (
	StatusDelivered = "delivered"
	// StatusBooked: the courier accepted the parcel, maybe with its tracking number.
	StatusBooked = "booked"
	// StatusCancelled: the courier will not collect it.
	StatusCancelled = "cancelled"
	// StatusReturned: it is on its way back, or back, at the store.
	StatusReturned = "returned"
	StatusOther    = "other"
)

// Event is a verified courier callback in the shape every adapter shares.
type Event struct {
	// Ref and Reference name a booked parcel: the provider's id and the
	// store's own. Either may be empty; without both, the tracking number tells.
	Ref         string
	Reference   string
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
	// not authentic) and reads it; one callback may tell about several parcels,
	// or none. It must not trust anything unsigned.
	ParseNotification(ctx context.Context, n Notification) ([]Event, error)
}

// Party is who a parcel leaves from or goes to.
type Party struct {
	Name     string
	Phone    string
	Email    string
	Address  string
	Note     string
	Location Location
}

type BookingItem struct {
	Name       string
	SKU        string
	Price      decimal.Decimal
	Quantity   int
	WeightGram int
}

// BookingRequest asks a courier to collect a parcel.
type BookingRequest struct {
	// Reference is the store's own number for it, unique per booking and at most
	// 25 characters. Asking again under the same one must not send two couriers.
	Reference   string
	Sender      Party
	Recipient   Party
	CourierCode string
	ServiceCode string
	WeightGram  int
	Value       decimal.Decimal
	Items       []BookingItem
	Note        string
}

// Booking is a parcel the provider accepted.
type Booking struct {
	// Ref is the provider's id for it.
	Ref string
	// TrackingNo may come later, in an Event.
	TrackingNo string
	// Price is what the provider charges the store.
	Price decimal.Decimal
	// PickupAt is when the courier comes; nil when not told.
	PickupAt *time.Time
	TrackURL string
}

// BookingRef names a booked parcel to its provider.
type BookingRef struct {
	Ref        string
	Reference  string
	TrackingNo string
}

// Refusal is the provider's definite no, with its reason: nothing was booked
// or cancelled. Any other error leaves open whether it was.
type Refusal struct{ Reason string }

func (r *Refusal) Error() string { return "shipping provider refused: " + r.Reason }

// Booker is a carrier that sends the courier when asked (RFC 0022 §4). A
// provider reports only about parcels booked through it.
type Booker interface {
	Book(ctx context.Context, req BookingRequest) (*Booking, error)
	CancelBooking(ctx context.Context, b BookingRef, reason string) error
	// TrackBooking is everything known about the parcel, oldest first.
	TrackBooking(ctx context.Context, b BookingRef) ([]Event, error)
}
