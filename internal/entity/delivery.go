package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// DocDeliveryTrip numbers the trips of the store's drivers (RFC 0023).
const DocDeliveryTrip DocType = "DELIVERY_TRIP"

const (
	// PaymentCOD is what checkout calls paying at the door, and the provider of
	// the cash a driver collects.
	PaymentCOD = "cod"
	// PaymentCash is the method of that cash.
	PaymentCash = "CASH"
)

// CODSettings is paying at the door, for orders the store's own courier brings.
type CODSettings struct {
	Enabled bool `json:"enabled"`
	// MaxTotal caps an order's total; 0 means no cap.
	MaxTotal decimal.Decimal `json:"max_total"`
	// GuestAllowed lets shoppers without an account use it.
	GuestAllowed bool `json:"guest_allowed"`
}

// Allows is whether an order of this total may be paid at the door.
func (c CODSettings) Allows(signedIn bool, total decimal.Decimal) bool {
	return c.Enabled && total.IsPositive() && (signedIn || c.GuestAllowed) &&
		(c.MaxTotal.IsZero() || total.LessThanOrEqual(c.MaxTotal))
}

// Driver is a dashboard user who brings orders.
type Driver struct {
	ID       string
	Name     string
	Email    string
	Phone    string
	Vehicle  string
	PlateNo  string
	IsActive bool
	// OpenTrips are assigned or on the road; only loaded in the list.
	OpenTrips int
	// Branch the driver works for; only its orders go on their trips.
	BranchID   string
	BranchName string
}

var driverVehicles = map[string]bool{"motorcycle": true, "car": true, "van": true}

func ValidVehicle(v string) bool { return driverVehicles[v] }

type TripStatus string

const (
	TripAssigned  TripStatus = "assigned"
	TripOnRoad    TripStatus = "on_road"
	TripDone      TripStatus = "done"
	TripCancelled TripStatus = "cancelled"
)

func (s TripStatus) Valid() bool {
	switch s {
	case TripAssigned, TripOnRoad, TripDone, TripCancelled:
		return true
	}
	return false
}

// Open: the orders on it belong to it.
func (s TripStatus) Open() bool { return s == TripAssigned || s == TripOnRoad }

type StopStatus string

const (
	StopPending   StopStatus = "pending"
	StopHeading   StopStatus = "heading"
	StopDelivered StopStatus = "delivered"
	StopFailed    StopStatus = "failed"
)

// StopFailOther needs a note.
const StopFailOther = "other"

// stopFailures are why a delivery failed, as the shopper reads them.
var stopFailures = map[string]string{
	"not_home":      "Tidak ada orang di alamat tujuan",
	"wrong_address": "Alamat tidak ditemukan",
	"refused":       "Pesanan ditolak penerima",
	"unreachable":   "Penerima tidak bisa dihubungi",
	StopFailOther:   "",
}

// StopFailure is the text of a reason; ok is false for an unknown one.
func StopFailure(reason string) (text string, ok bool) {
	text, ok = stopFailures[reason]
	return text, ok
}

// DeliveryStop is one order on a trip.
type DeliveryStop struct {
	ID           string
	TripID       string
	OrderID      string
	Seq          int
	Status       StopStatus
	FailReason   string
	Note         string
	ReceiverName string
	PhotoURL     string
	FinishedAt   *time.Time
	// Order is the parcel as the driver sees it.
	Order *Order `gorm:"-"`
}

func (s *DeliveryStop) Finished() bool { return s.Status == StopDelivered || s.Status == StopFailed }

// Pin is where the order goes on the map; nil when that is not known.
func (s *DeliveryStop) Pin() *Point {
	if s.Order == nil || s.Order.Address == nil || s.Order.Address.Latitude == nil || s.Order.Address.Longitude == nil {
		return nil
	}
	return &Point{Latitude: *s.Order.Address.Latitude, Longitude: *s.Order.Address.Longitude}
}

type DeliveryTrip struct {
	ID         string
	Number     string
	Driver     Driver
	Status     TripStatus
	BranchID   string
	BranchName string
	Notes      string
	CreatedAt  time.Time
	StartedAt  *time.Time
	FinishedAt *time.Time
	// Counts of its stops.
	StopCount      int
	DeliveredCount int
	FailedCount    int
	// Stops are loaded with a single trip, not in lists.
	Stops    []DeliveryStop
	Cash     TripCash
	Position *DriverPosition
}

// Stop finds one of the loaded stops.
func (t *DeliveryTrip) Stop(id string) *DeliveryStop {
	for i := range t.Stops {
		if t.Stops[i].ID == id {
			return &t.Stops[i]
		}
	}
	return nil
}

type Point struct {
	Latitude  float64
	Longitude float64
}

// Route is the way along the roads: metres and seconds.
type Route struct {
	// Store is where the store is, also when there is no line; nil when unknown.
	Store *Point
	// FromStore: it starts at the store, as the driver has not left or is off the map.
	FromStore bool
	Line      []Point
	Distance  float64
	Duration  float64
	Legs      []RouteLeg
	// Passed is the way already driven: from the store past the finished stops to
	// the driver, along the roads. Only the last position is kept, so it is the
	// likely way, not a recording.
	Passed []Point
}

// RouteLeg ends at a stop; StopID is set for a trip's route.
type RouteLeg struct {
	StopID   string
	Distance float64
	Duration float64
}

// DriverSummary is what a driver sees of their own work.
type DriverSummary struct {
	// Branch is empty when the store has only one.
	Branch string
	// Remaining stops of open trips, and the cash to collect there.
	Remaining int
	ToCollect decimal.Decimal
	// CashHeld was collected on any trip and not handed over yet.
	CashHeld decimal.Decimal
	// Days end with today; none is missing.
	Days []DriverDay
}

type DriverDay struct {
	Date      time.Time
	Delivered int
	Failed    int
}

// TripCash is the cash collected at the doors of a trip.
type TripCash struct {
	Collected decimal.Decimal
	// Held is still with the driver.
	Held decimal.Decimal
}

type DriverPosition struct {
	Latitude  float64
	Longitude float64
	Accuracy  float64
	UpdatedAt time.Time
}

// PositionFreshFor is how long the shopper is shown a position.
const PositionFreshFor = 15 * time.Minute

// OrderDelivery is an order's latest place on a trip.
type OrderDelivery struct {
	TripID       string
	TripNumber   string
	TripStatus   TripStatus
	StopID       string
	StopStatus   StopStatus
	FailReason   string
	Note         string
	ReceiverName string
	PhotoURL     string
	Driver       Driver
}

type TripFilter struct {
	// Statuses keeps trips in any of these; empty keeps all.
	Statuses []TripStatus
	DriverID string
	// CashHeld keeps trips whose driver still holds cash.
	CashHeld bool
	// Query matches the trip number, or an order number on it.
	Query string
	Page  int
	Limit int
}

type TripInput struct {
	DriverID string
	Notes    string
	// OrderNos in the order to visit them.
	OrderNos []string
}

// TripDeposit is a driver handing over the cash of a trip.
type TripDeposit struct {
	ClientID      string
	CashAccountID string
	// Amount is what was really handed over.
	Amount decimal.Decimal
	Note   string
}

// CODDeposit books that cash (RFC 0023 §3).
type CODDeposit struct {
	ClientID      string
	CashAccountID string
	PaymentIDs    []string
	// BranchID is the trip's: its cash stays in the branch, or goes to the company.
	BranchID string
	Amount   decimal.Decimal
	// Reference names the trip.
	Reference string
	Notes     string
}

// WithDriver: a driver has the parcel with them now.
func (o *Order) WithDriver() bool {
	return o.Delivery != nil && o.Status == OrderShipped && o.Delivery.TripStatus == TripOnRoad
}
