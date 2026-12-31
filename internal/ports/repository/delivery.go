package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// DeliveryRepository keeps the store's drivers and their trips (RFC 0023).
// Single reads return ErrRecordNotFound.
type DeliveryRepository interface {
	Drivers(ctx context.Context) ([]entity.Driver, error)
	Driver(ctx context.Context, tx *gorm.DB, id string) (*entity.Driver, error)
	// Candidates are active admins whose role may drive and who are no drivers.
	Candidates(ctx context.Context) ([]entity.Driver, error)
	CreateDriver(ctx context.Context, d *entity.Driver) error
	UpdateDriver(ctx context.Context, d *entity.Driver) error

	// ReadyOrderIDs may be put on a trip, oldest first.
	ReadyOrderIDs(ctx context.Context, query string, limit int) (ids []string, hasMore bool, err error)
	// OrderIDs finds orders by number, in no particular order.
	OrderIDs(ctx context.Context, tx *gorm.DB, orderNos []string) (map[string]string, error)

	ListTrips(ctx context.Context, f entity.TripFilter) (trips []entity.DeliveryTrip, hasMore bool, err error)
	// DriverSummary has only the days since from on which a stop was finished.
	DriverSummary(ctx context.Context, driverID string, from time.Time) (*entity.DriverSummary, error)
	// Trip loads the stops without their orders, the cash and the position.
	Trip(ctx context.Context, id string) (*entity.DeliveryTrip, error)
	// LockTrip locks the trip's row until tx ends. Its stops may still change
	// until their orders are locked: read them again with Stops.
	LockTrip(ctx context.Context, tx *gorm.DB, id string) (*entity.DeliveryTrip, error)
	Stops(ctx context.Context, tx *gorm.DB, tripID string) ([]entity.DeliveryStop, error)
	// SaveTrip inserts (create) or updates driver and notes, and replaces the stops.
	SaveTrip(ctx context.Context, tx *gorm.DB, t *entity.DeliveryTrip, actor string, create bool) error
	// AddStop comes after the trip's other stops, which stay as they are.
	AddStop(ctx context.Context, tx *gorm.DB, tripID, orderID string) error
	SetTripStatus(ctx context.Context, tx *gorm.DB, id string, to entity.TripStatus, at time.Time) error
	// PinOrder sets the map pin of an order's address.
	PinOrder(ctx context.Context, orderID string, p entity.Point) error
	SaveStop(ctx context.Context, tx *gorm.DB, s *entity.DeliveryStop) error

	// HeldCash are the trip's cash payments not handed over yet.
	HeldCash(ctx context.Context, tx *gorm.DB, tripID string) ([]string, error)
	// SetPosition does nothing (false) unless the driver's trip is on the road.
	SetPosition(ctx context.Context, tripID, driverID string, p entity.DriverPosition) (bool, error)
	Position(ctx context.Context, tripID string) (*entity.DriverPosition, error)
	// StopsBefore counts the stops the driver still visits before this one.
	StopsBefore(ctx context.Context, stopID string) (int, error)
}
