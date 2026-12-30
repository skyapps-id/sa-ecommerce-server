package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Booking statuses.
const (
	// BookingRequested: the provider was asked and its answer is not known.
	BookingRequested = "requested"
	BookingBooked    = "booked"
	BookingPickedUp  = "picked_up"
	BookingDelivered = "delivered"
	BookingReturned  = "returned"
	BookingCancelled = "cancelled"
	BookingFailed    = "failed"
)

// ShipmentBooking is a courier asked to collect an order through the shipping
// provider (RFC 0022 §4). The courier and service are the order's own.
type ShipmentBooking struct {
	ID       string
	OrderID  string
	Provider string
	// Reference is the store's number for it, unique per booking.
	Reference   string
	ProviderRef string
	Status      string
	// TrackingNo may come after the booking.
	TrackingNo string
	// Price is what the provider charges the store.
	Price     decimal.Decimal
	PickupAt  *time.Time
	TrackURL  string
	Error     string
	CreatedBy *string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Waiting: a courier was asked and has not collected the parcel, so the order
// must not be cancelled under it.
func (b *ShipmentBooking) Waiting() bool {
	return b != nil && (b.Status == BookingRequested || b.Status == BookingBooked)
}

// Open: the provider still has something to tell about it.
func (b *ShipmentBooking) Open() bool {
	return b != nil && (b.Status == BookingBooked || b.Status == BookingPickedUp)
}

var bookingRank = map[string]int{BookingRequested: 0, BookingBooked: 1, BookingPickedUp: 2, BookingDelivered: 3,
	BookingReturned: 3, BookingCancelled: 3, BookingFailed: 3}

// CanBecome keeps late or repeated reports from turning a booking back.
func (b *ShipmentBooking) CanBecome(status string) bool {
	return bookingRank[status] > bookingRank[b.Status]
}

// Bookable: packed, going by a provider's courier, and nobody was asked yet
// (or the provider's answer got lost).
func (o *Order) Bookable() bool {
	return o.Status == OrderProcessing && !o.IsPickup() && o.CourierCode != CourierStore && o.Address != nil &&
		!o.CancelWaiting() && (!o.Booking.Waiting() || o.Booking.Status == BookingRequested)
}
