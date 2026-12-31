package usecase

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// DoorOrders is what a driver's trip does to its orders (RFC 0023), in the
// trip's transaction and with the order locked.
type DoorOrders interface {
	LockForTrip(ctx context.Context, tx *gorm.DB, id string) (*entity.Order, error)
	// SetOut makes the order SHIPPED, unless it already was.
	SetOut(ctx context.Context, tx *gorm.DB, o *entity.Order, adminID, note string) error
	// DoorStep records a step of the parcel for the shopper.
	DoorStep(ctx context.Context, tx *gorm.DB, o *entity.Order, adminID, step, note string) error
	// Arrive makes the order DELIVERED; cash also books its total as collected
	// by the driver. COD_UNPAID when it still has to be paid.
	Arrive(ctx context.Context, tx *gorm.DB, o *entity.Order, adminID, note string, cash bool) error
	// DoorQRIS starts a QRIS payment for an unpaid COD order. Not in a transaction.
	DoorQRIS(ctx context.Context, orderNo string) (*DoorPayment, error)
	DoorPayable() bool
	Get(ctx context.Context, orderNo string, access OrderAccess) (*entity.Order, error)
}

// CashDeposits books cash a driver hands over.
type CashDeposits interface {
	// DepositCOD pays the collected cash into an account, in the caller's
	// transaction, with a cash adjustment when the amount differs. The same
	// ClientID books once.
	DepositCOD(ctx context.Context, tx *gorm.DB, actor string, in entity.CODDeposit) error
}

// TripActor is who acts on a trip: its driver, or an admin who manages
// deliveries. Anyone else does not find the trip.
type TripActor struct {
	ID string
	// All opens every trip, not only their own.
	All bool
}

// DoorPayment is a cashless payment shown on the driver's phone.
type DoorPayment struct {
	*entity.Payment
	// SimulatorURL is where a test code is paid; empty in production.
	SimulatorURL string
}

type DeliveryUsecase interface {
	Drivers(ctx context.Context) ([]entity.Driver, error)
	// Candidates are active users who may drive but are no drivers yet.
	Candidates(ctx context.Context) ([]entity.Driver, error)
	AddDriver(ctx context.Context, d entity.Driver) (*entity.Driver, error)
	UpdateDriver(ctx context.Context, d entity.Driver) (*entity.Driver, error)

	// ReadyOrders may be put on a trip, oldest first.
	ReadyOrders(ctx context.Context, query string) (orders []entity.Order, hasMore bool, err error)
	Trips(ctx context.Context, f entity.TripFilter) (trips []entity.DeliveryTrip, hasMore bool, err error)
	// DriverSummary covers the last seven days.
	DriverSummary(ctx context.Context, driverID string) (*entity.DriverSummary, error)
	Trip(ctx context.Context, actor TripActor, id string) (*entity.DeliveryTrip, error)
	// Route leads from the driver (the store before they start) past the stops
	// still to visit. It is empty when there is no way to show.
	Route(ctx context.Context, actor TripActor, id string) (*entity.Route, error)
	// Pin marks where a stop is, on its order's address only.
	Pin(ctx context.Context, actor TripActor, id, stopID string, p entity.Point) (*entity.DeliveryTrip, error)
	// SaveTrip creates (id "") or changes a trip that has not started.
	SaveTrip(ctx context.Context, actor, id string, in entity.TripInput) (*entity.DeliveryTrip, error)
	// AddOrder puts one more order at the end of a trip that has not started.
	AddOrder(ctx context.Context, id, orderNo string) (*entity.DeliveryTrip, error)
	CancelTrip(ctx context.Context, id string) (*entity.DeliveryTrip, error)

	Start(ctx context.Context, actor TripActor, id string) (*entity.DeliveryTrip, error)
	// Head makes a stop the one the driver goes to now.
	Head(ctx context.Context, actor TripActor, id, stopID string) (*entity.DeliveryTrip, error)
	Arrive(ctx context.Context, actor TripActor, id, stopID string, in ArriveInput) (*entity.DeliveryTrip, error)
	Fail(ctx context.Context, actor TripActor, id, stopID, reason, note string) (*entity.DeliveryTrip, error)
	// QRIS starts (or shows again) a cashless payment at the door.
	QRIS(ctx context.Context, actor TripActor, id, stopID string) (*DoorPayment, error)
	Finish(ctx context.Context, actor TripActor, id string) (*entity.DeliveryTrip, error)
	// SetPosition is only taken while the trip is on the road.
	SetPosition(ctx context.Context, driverID, id string, p entity.DriverPosition) error
	Deposit(ctx context.Context, actor, id string, in entity.TripDeposit) (*entity.DeliveryTrip, error)

	// DriverOf is who brings the shopper's order now; empty when nobody does.
	DriverOf(ctx context.Context, orderNo string, access OrderAccess) (OrderDriver, error)
}

// OrderDriver is what a shopper sees of the driver until their own stop is
// finished: the position, the way from there past the stops before theirs, and
// where the other stops are, but never whose.
type OrderDriver struct {
	Delivery *entity.OrderDelivery
	Position *entity.DriverPosition
	// Way is nil when it is not known.
	Way *entity.Route
	// Passed is the way already driven, from the store on.
	Passed []entity.Point
	Store  *entity.Point
	// Stops are all of the trip in the order they are visited; empty once this
	// order's is finished.
	Stops []OrderStop
}

// OrderStop is a stop of the trip as another shopper may see it.
type OrderStop struct {
	Mine bool
	Done bool
	// At is nil without a map pin.
	At *entity.Point
}

type ArriveInput struct {
	ReceiverName string
	Note         string
	PhotoURL     string
	// Cash: the driver took the order's total in cash.
	Cash bool
}
