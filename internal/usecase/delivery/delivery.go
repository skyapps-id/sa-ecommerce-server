// Package delivery runs the store's own deliveries (RFC 0023): drivers, the
// trips they are given, and what happens at each door.
package delivery

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/routing"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.DeliveryUsecase = (*Usecase)(nil)

const (
	// MaxStops is more doors than a driver reaches in a day.
	MaxStops = 100
	// maxReady is how many waiting orders the trip form loads.
	maxReady = 200
)

type Deps struct {
	Repo   repository.DeliveryRepository
	Orders repository.OrderRepository
	Admins repository.AdminRepository
	// Door moves the orders; Cash books what the driver hands over.
	Door    usecase.DoorOrders
	Cash    usecase.CashDeposits
	Numbers usecase.DocNumbers
	TM      usecase.TransactionManager
	// Shipping knows where each branch is.
	Shipping interface {
		Settings(ctx context.Context, branchID string) (*entity.ShippingSettings, error)
	}
	Branches interface {
		Get(ctx context.Context, tx *gorm.DB, id string) (*entity.Branch, error)
	}
	// Router is nil when no routing server is configured.
	Router routing.Router
}

type Usecase struct{ Deps }

func NewUsecase(d Deps) *Usecase { return &Usecase{Deps: d} }

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

// wrap passes business errors through and hides the rest.
func wrap(ctx context.Context, msg string, err error) error {
	var appErr *apperror.AppError
	if err == nil || errors.As(err, &appErr) {
		return err
	}
	return internal(ctx, msg, err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func tripNotFound() error   { return apperror.New(apperror.TripNotFound, "trip not found") }
func driverNotFound() error { return apperror.New(apperror.DriverNotFound, "driver not found") }
func badState(msg string) error {
	return apperror.New(apperror.TripInvalidState, msg)
}

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

func text(field, s string, limit int) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > limit {
		return "", invalid(field, "too long")
	}
	return s, nil
}

// maxTries bounds how often a transaction the database gave up on is run.
const maxTries = 3

// inTx is the order flow's: again when PostgreSQL broke a deadlock with it.
func (u *Usecase) inTx(ctx context.Context, fn func(tx *gorm.DB) error) error {
	for try := 1; ; try++ {
		err := u.TM.WithTransaction(ctx, fn)
		var pg *pgconn.PgError
		if try == maxTries || !errors.As(apperror.Cause(err), &pg) || pg.Code != "40P01" && pg.Code != "40001" {
			return err
		}
	}
}

// --- Drivers ----------------------------------------------------------------

func (u *Usecase) Drivers(ctx context.Context) ([]entity.Driver, error) {
	out, err := u.Repo.Drivers(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to list drivers", err)
	}
	return out, nil
}

func (u *Usecase) Candidates(ctx context.Context) ([]entity.Driver, error) {
	out, err := u.Repo.Candidates(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to list users who may drive", err)
	}
	return out, nil
}

func cleanDriver(d *entity.Driver) error {
	phone, ok := contact.NormalizePhone(d.Phone)
	if !ok {
		return invalid("phone", "8 to 15 digits, may start with +")
	}
	d.Phone = phone
	if !entity.ValidVehicle(d.Vehicle) {
		return invalid("vehicle", "motorcycle, car or van")
	}
	var err error
	d.PlateNo, err = text("plate_no", strings.ToUpper(strings.Join(strings.Fields(d.PlateNo), " ")), 15)
	return err
}

func (u *Usecase) driver(ctx context.Context, tx *gorm.DB, id string) (*entity.Driver, error) {
	if !validID(id) {
		return nil, driverNotFound()
	}
	d, err := u.Repo.Driver(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, driverNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read driver", err)
	}
	return d, nil
}

func (u *Usecase) AddDriver(ctx context.Context, d entity.Driver) (*entity.Driver, error) {
	if err := cleanDriver(&d); err != nil {
		return nil, err
	}
	if !validID(d.ID) {
		return nil, invalid("user_id", "required")
	}
	a, err := u.Admins.FindByID(ctx, d.ID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, internal(ctx, "failed to read user", err)
	}
	if err != nil || !a.IsActive || !a.Can(entity.PermDeliveryDrive) {
		return nil, invalid("user_id", "an active user whose role may drive")
	}
	if err := u.placed(ctx, &d, a, branch.Default(ctx)); err != nil {
		return nil, err
	}
	d.IsActive = true
	if err := u.Repo.CreateDriver(ctx, &d); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return nil, apperror.New(apperror.DriverExists, "this user is a driver already")
		}
		return nil, internal(ctx, "failed to save driver", err)
	}
	return u.driver(ctx, nil, d.ID)
}

// placed gives a driver their branch, one their account reaches; from is used
// when none is named.
func (u *Usecase) placed(ctx context.Context, d *entity.Driver, a *entity.Admin, from string) error {
	if d.BranchID == "" {
		d.BranchID = from
	}
	b, err := u.Branches.Get(ctx, nil, d.BranchID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return invalid("branch_id", "unknown branch")
	}
	if err != nil {
		return internal(ctx, "failed to read branch", err)
	}
	if d.BranchID = b.ID; !a.Reaches(b.ID) {
		return invalid("branch_id", "this user has no access to the branch")
	}
	return nil
}

func (u *Usecase) UpdateDriver(ctx context.Context, d entity.Driver) (*entity.Driver, error) {
	if err := cleanDriver(&d); err != nil {
		return nil, err
	}
	old, err := u.driver(ctx, nil, d.ID)
	if err != nil {
		return nil, err
	}
	if d.BranchID == "" {
		d.BranchID = old.BranchID
	}
	if d.BranchID != old.BranchID {
		a, err := u.Admins.FindByID(ctx, d.ID)
		if err != nil {
			return nil, internal(ctx, "failed to read user", err)
		}
		if err := u.placed(ctx, &d, a, ""); err != nil {
			return nil, err
		}
		work, err := u.Repo.DriverSummary(ctx, d.ID, clock.Now())
		if err != nil {
			return nil, internal(ctx, "failed to read a driver's work", err)
		}
		if old.OpenTrips > 0 || work.CashHeld.IsPositive() {
			return nil, apperror.New(apperror.BranchInUse, "finish the driver's trips and cash first").
				WithDetails(map[string]string{"branch_id": "has open trips or cash"})
		}
	}
	if err := u.Repo.UpdateDriver(ctx, &d); err != nil {
		return nil, internal(ctx, "failed to save driver", err)
	}
	return u.driver(ctx, nil, d.ID)
}

// --- Trips ------------------------------------------------------------------

func (u *Usecase) ReadyOrders(ctx context.Context, query string) ([]entity.Order, bool, error) {
	query = strings.TrimSpace(query)
	if r := []rune(query); len(r) > 100 {
		query = string(r[:100])
	}
	ids, more, err := u.Repo.ReadyOrderIDs(ctx, query, maxReady)
	if err != nil {
		return nil, false, internal(ctx, "failed to list orders to deliver", err)
	}
	byID, err := u.Orders.ForTrips(ctx, ids)
	if err != nil {
		return nil, false, internal(ctx, "failed to load orders", err)
	}
	out := make([]entity.Order, 0, len(ids))
	for _, id := range ids {
		if o := byID[id]; o != nil {
			out = append(out, *o)
		}
	}
	return out, more, nil
}

func (u *Usecase) Trips(ctx context.Context, f entity.TripFilter) ([]entity.DeliveryTrip, bool, error) {
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, false, invalid("status", "assigned, on_road, done or cancelled")
		}
	}
	if f.DriverID != "" && !validID(f.DriverID) {
		return nil, false, invalid("driver_id", "must be an id")
	}
	f.Page = max(f.Page, 1)
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 20
	}
	f.Query = strings.TrimSpace(f.Query)
	if r := []rune(f.Query); len(r) > 100 {
		f.Query = string(r[:100])
	}
	out, more, err := u.Repo.ListTrips(ctx, f)
	if err != nil {
		return nil, false, internal(ctx, "failed to list trips", err)
	}
	return out, more, nil
}

// summaryDays is how far back a driver sees their own work, today included.
const summaryDays = 7

func (u *Usecase) DriverSummary(ctx context.Context, driverID string) (*entity.DriverSummary, error) {
	first := clock.Today().AddDate(0, 0, 1-summaryDays)
	y, m, d := first.Date()
	out, err := u.Repo.DriverSummary(ctx, driverID, time.Date(y, m, d, 0, 0, 0, 0, clock.Jakarta))
	if err != nil {
		return nil, internal(ctx, "failed to summarize a driver's work", err)
	}
	days := make([]entity.DriverDay, summaryDays)
	for i := range days {
		days[i].Date = first.AddDate(0, 0, i)
		for _, x := range out.Days {
			if x.Date.Format(time.DateOnly) == days[i].Date.Format(time.DateOnly) {
				days[i].Delivered, days[i].Failed = x.Delivered, x.Failed
			}
		}
	}
	out.Days = days
	return out, nil
}

func (u *Usecase) Trip(ctx context.Context, actor usecase.TripActor, id string) (*entity.DeliveryTrip, error) {
	if !validID(id) {
		return nil, tripNotFound()
	}
	t, err := u.Repo.Trip(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !actor.All && t.Driver.ID != actor.ID {
		return nil, tripNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to load trip", err)
	}
	ids := make([]string, len(t.Stops))
	for i, s := range t.Stops {
		ids[i] = s.OrderID
	}
	byID, err := u.Orders.ForTrips(ctx, ids)
	if err != nil {
		return nil, internal(ctx, "failed to load orders", err)
	}
	for i := range t.Stops {
		t.Stops[i].Order = byID[t.Stops[i].OrderID]
	}
	return t, nil
}

// lock takes the trip for a change; everything else comes after it.
func (u *Usecase) lock(ctx context.Context, tx *gorm.DB, actor usecase.TripActor, id string) (*entity.DeliveryTrip, error) {
	if !validID(id) {
		return nil, tripNotFound()
	}
	t, err := u.Repo.LockTrip(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !actor.All && t.Driver.ID != actor.ID {
		return nil, tripNotFound()
	}
	return t, err
}

// lockOrders locks orders by id, always in the same order.
func (u *Usecase) lockOrders(ctx context.Context, tx *gorm.DB, ids []string) (map[string]*entity.Order, error) {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	out := map[string]*entity.Order{}
	for _, id := range slices.Compact(ids) {
		o, err := u.Door.LockForTrip(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		out[id] = o
	}
	return out, nil
}

func (u *Usecase) SaveTrip(ctx context.Context, actor, id string, in entity.TripInput) (*entity.DeliveryTrip, error) {
	notes, err := text("notes", in.Notes, 300)
	if err != nil {
		return nil, err
	}
	nos := []string{}
	for _, no := range in.OrderNos {
		if no = strings.TrimSpace(no); no == "" || slices.Contains(nos, no) {
			return nil, invalid("order_nos", "each order once")
		}
		nos = append(nos, no)
	}
	if len(nos) == 0 || len(nos) > MaxStops {
		return nil, invalid("order_nos", "1 to 100 orders")
	}
	all := usecase.TripActor{ID: actor, All: true}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		t := &entity.DeliveryTrip{}
		var ids []string
		if id != "" {
			var err error
			if t, err = u.lock(ctx, tx, all, id); err != nil {
				return err
			}
			if t.Status != entity.TripAssigned {
				return badState("only a trip that has not started can be changed")
			}
			old, err := u.Repo.Stops(ctx, tx, id)
			if err != nil {
				return err
			}
			for _, s := range old {
				ids = append(ids, s.OrderID)
			}
		}
		d, err := u.driver(ctx, tx, in.DriverID)
		if err != nil {
			return err
		}
		if !d.IsActive && d.ID != t.Driver.ID {
			return apperror.New(apperror.DriverInactive, "this driver is switched off")
		}
		t.Driver, t.BranchID, t.Notes = *d, d.BranchID, notes
		byNo, err := u.Repo.OrderIDs(ctx, tx, nos)
		if err != nil {
			return err
		}
		for _, oid := range byNo {
			ids = append(ids, oid)
		}
		orders, err := u.lockOrders(ctx, tx, ids)
		if err != nil {
			return err
		}
		t.Stops = nil
		for _, no := range nos {
			o := orders[byNo[no]]
			if err := addable(o, no, id, t.BranchID); err != nil {
				return err
			}
			t.Stops = append(t.Stops, entity.DeliveryStop{OrderID: o.ID})
		}
		if id == "" {
			if t.Number, err = u.Numbers.Next(ctx, tx, entity.DocDeliveryTrip, clock.Today()); err != nil {
				return err
			}
		}
		if err := u.Repo.SaveTrip(ctx, tx, t, actor, id == ""); err != nil {
			return err
		}
		id = t.ID
		return nil
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save trip", err)
	}
	return u.Trip(ctx, all, id)
}

// addable tells why o cannot go on the trip, which is new when id is "".
func addable(o *entity.Order, no, id, branchID string) error {
	details := map[string]string{"order_no": no}
	if o != nil && o.OnTrip() && o.Delivery.TripID != id {
		details["trip"] = o.Delivery.TripNumber
		return apperror.New(apperror.OrderInTrip, "this order is on another trip").WithDetails(details)
	}
	if o != nil && o.BranchID != branchID {
		return apperror.New(apperror.BranchMismatch, "this order ships from another branch than the driver's").WithDetails(details)
	}
	// Its own place on this trip does not count against it.
	if o != nil && o.OnTrip() {
		o.Delivery = nil
	}
	if o == nil || !o.Deliverable() {
		return apperror.New(apperror.OrderNotDeliverable, "this order is not ready for a driver").WithDetails(details)
	}
	return nil
}

func (u *Usecase) AddOrder(ctx context.Context, id, orderNo string) (*entity.DeliveryTrip, error) {
	orderNo = strings.TrimSpace(orderNo)
	return u.change(ctx, usecase.TripActor{All: true}, id, func(tx *gorm.DB, t *entity.DeliveryTrip) error {
		if t.Status != entity.TripAssigned {
			return badState("only a trip that has not started can be changed")
		}
		if !t.Driver.IsActive {
			return apperror.New(apperror.DriverInactive, "this driver is switched off")
		}
		byNo, err := u.Repo.OrderIDs(ctx, tx, []string{orderNo})
		if err != nil {
			return err
		}
		var o *entity.Order
		if oid := byNo[orderNo]; oid != "" {
			if o, err = u.Door.LockForTrip(ctx, tx, oid); err != nil {
				return err
			}
		}
		if o != nil && o.OnTrip() && o.Delivery.TripID == t.ID {
			return nil // sent twice
		}
		if err := addable(o, orderNo, t.ID, t.BranchID); err != nil {
			return err
		}
		if t.StopCount >= MaxStops {
			return invalid("order_no", "a trip has at most 100 orders")
		}
		return u.Repo.AddStop(ctx, tx, t.ID, o.ID)
	})
}

// change runs fn on the locked trip and returns the trip after it.
func (u *Usecase) change(ctx context.Context, actor usecase.TripActor, id string, fn func(tx *gorm.DB, t *entity.DeliveryTrip) error) (*entity.DeliveryTrip, error) {
	err := u.inTx(ctx, func(tx *gorm.DB) error {
		t, err := u.lock(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		return fn(tx, t)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to change trip", err)
	}
	return u.Trip(ctx, actor, id)
}

func (u *Usecase) CancelTrip(ctx context.Context, id string) (*entity.DeliveryTrip, error) {
	return u.change(ctx, usecase.TripActor{All: true}, id, func(tx *gorm.DB, t *entity.DeliveryTrip) error {
		if t.Status != entity.TripAssigned {
			return badState("only a trip that has not started can be cancelled")
		}
		return u.Repo.SetTripStatus(ctx, tx, t.ID, entity.TripCancelled, clock.Now())
	})
}

func label(t *entity.DeliveryTrip) string { return "driver: " + t.Driver.Name + " (" + t.Number + ")" }

func (u *Usecase) Start(ctx context.Context, actor usecase.TripActor, id string) (*entity.DeliveryTrip, error) {
	return u.change(ctx, actor, id, func(tx *gorm.DB, t *entity.DeliveryTrip) error {
		if t.Status == entity.TripOnRoad {
			// Tapped twice.
			return nil
		}
		if t.Status != entity.TripAssigned {
			return badState("this trip has ended")
		}
		stops, err := u.Repo.Stops(ctx, tx, t.ID)
		if err != nil {
			return err
		}
		ids := make([]string, len(stops))
		for i, s := range stops {
			ids[i] = s.OrderID
		}
		orders, err := u.lockOrders(ctx, tx, ids)
		if err != nil {
			return err
		}
		// An order cancelled meanwhile has left the trip.
		if stops, err = u.Repo.Stops(ctx, tx, t.ID); err != nil {
			return err
		}
		if len(stops) == 0 {
			return badState("this trip has no orders left")
		}
		if err := u.Repo.SetTripStatus(ctx, tx, t.ID, entity.TripOnRoad, clock.Now()); err != nil {
			return err
		}
		for _, s := range stops {
			if err := u.Door.SetOut(ctx, tx, orders[s.OrderID], actor.ID, label(t)); err != nil {
				return err
			}
		}
		return nil
	})
}

// atDoor changes one stop of a trip on the road, with its order locked.
func (u *Usecase) atDoor(ctx context.Context, actor usecase.TripActor, id, stopID string,
	fn func(tx *gorm.DB, t *entity.DeliveryTrip, s *entity.DeliveryStop, o *entity.Order) error) (*entity.DeliveryTrip, error) {
	return u.change(ctx, actor, id, func(tx *gorm.DB, t *entity.DeliveryTrip) error {
		var err error
		if t.Stops, err = u.Repo.Stops(ctx, tx, t.ID); err != nil {
			return err
		}
		s := t.Stop(stopID)
		if s == nil {
			return tripNotFound()
		}
		// The last handover ends the trip: sending it again still finds it.
		again := t.Status == entity.TripDone && s.Status == entity.StopDelivered
		if t.Status != entity.TripOnRoad && !again {
			return badState("this trip is not on the road")
		}
		orders, err := u.lockOrders(ctx, tx, []string{s.OrderID})
		if err != nil {
			return err
		}
		return fn(tx, t, s, orders[s.OrderID])
	})
}

func (u *Usecase) Head(ctx context.Context, actor usecase.TripActor, id, stopID string) (*entity.DeliveryTrip, error) {
	return u.atDoor(ctx, actor, id, stopID, func(tx *gorm.DB, t *entity.DeliveryTrip, s *entity.DeliveryStop, o *entity.Order) error {
		switch s.Status {
		case entity.StopHeading:
			return nil
		case entity.StopDelivered:
			return badState("this order was delivered")
		}
		for i := range t.Stops {
			if other := &t.Stops[i]; other.Status == entity.StopHeading {
				other.Status = entity.StopPending
				if err := u.Repo.SaveStop(ctx, tx, other); err != nil {
					return err
				}
			}
		}
		// Trying again forgets why it failed: the parcel's own story keeps it.
		s.Status, s.FailReason, s.Note, s.FinishedAt = entity.StopHeading, "", "", nil
		if err := u.Repo.SaveStop(ctx, tx, s); err != nil {
			return err
		}
		return u.Door.DoorStep(ctx, tx, o, actor.ID, entity.ShipmentOutForDelivery, "")
	})
}

func (u *Usecase) Arrive(ctx context.Context, actor usecase.TripActor, id, stopID string, in usecase.ArriveInput) (*entity.DeliveryTrip, error) {
	receiver, err := text("receiver_name", in.ReceiverName, 100)
	if err != nil {
		return nil, err
	}
	if receiver == "" {
		return nil, invalid("receiver_name", "required")
	}
	note, err := text("note", in.Note, 300)
	if err != nil {
		return nil, err
	}
	if len(in.PhotoURL) > 500 || in.PhotoURL != "" && !strings.HasPrefix(in.PhotoURL, "http://") && !strings.HasPrefix(in.PhotoURL, "https://") {
		return nil, invalid("photo_url", "the url of an uploaded image")
	}
	return u.atDoor(ctx, actor, id, stopID, func(tx *gorm.DB, t *entity.DeliveryTrip, s *entity.DeliveryStop, o *entity.Order) error {
		if s.Status == entity.StopDelivered {
			return nil
		}
		now := clock.Now()
		s.Status, s.FailReason, s.Note, s.ReceiverName, s.PhotoURL, s.FinishedAt =
			entity.StopDelivered, "", note, receiver, in.PhotoURL, &now
		if err := u.Repo.SaveStop(ctx, tx, s); err != nil {
			return err
		}
		if !slices.ContainsFunc(t.Stops, func(x entity.DeliveryStop) bool { return x.Status != entity.StopDelivered }) {
			// Nothing to bring back: the trip ends by itself.
			if err := u.Repo.SetTripStatus(ctx, tx, t.ID, entity.TripDone, now); err != nil {
				return err
			}
		}
		// Last: it may take the account and the invoice counter.
		return u.Door.Arrive(ctx, tx, o, actor.ID, "received by "+receiver+", "+label(t), in.Cash)
	})
}

func (u *Usecase) Fail(ctx context.Context, actor usecase.TripActor, id, stopID, reason, note string) (*entity.DeliveryTrip, error) {
	why, ok := entity.StopFailure(reason)
	if !ok {
		return nil, invalid("reason", "not_home, wrong_address, refused, unreachable or other")
	}
	note, err := text("note", note, 250)
	if err != nil {
		return nil, err
	}
	if reason == entity.StopFailOther && note == "" {
		return nil, invalid("note", "required")
	}
	if why != "" && note != "" {
		why += ": "
	}
	why += note
	return u.atDoor(ctx, actor, id, stopID, func(tx *gorm.DB, _ *entity.DeliveryTrip, s *entity.DeliveryStop, o *entity.Order) error {
		switch s.Status {
		case entity.StopFailed:
			return nil
		case entity.StopDelivered:
			return badState("this order was delivered")
		}
		now := clock.Now()
		s.Status, s.FailReason, s.Note, s.FinishedAt = entity.StopFailed, reason, note, &now
		if err := u.Repo.SaveStop(ctx, tx, s); err != nil {
			return err
		}
		return u.Door.DoorStep(ctx, tx, o, actor.ID, entity.ShipmentDeliveryFailed, why)
	})
}

func (u *Usecase) QRIS(ctx context.Context, actor usecase.TripActor, id, stopID string) (*usecase.DoorPayment, error) {
	t, err := u.Trip(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	s := t.Stop(stopID)
	if s == nil || s.Order == nil {
		return nil, tripNotFound()
	}
	if t.Status != entity.TripOnRoad || s.Finished() {
		return nil, badState("this order is not on its way")
	}
	return u.Door.DoorQRIS(ctx, s.Order.OrderNo)
}

func (u *Usecase) Finish(ctx context.Context, actor usecase.TripActor, id string) (*entity.DeliveryTrip, error) {
	return u.change(ctx, actor, id, func(tx *gorm.DB, t *entity.DeliveryTrip) error {
		if t.Status == entity.TripDone {
			return nil
		}
		if t.Status != entity.TripOnRoad {
			return badState("this trip is not on the road")
		}
		if t.DeliveredCount+t.FailedCount < t.StopCount {
			return badState("some orders have not been delivered or marked failed")
		}
		return u.Repo.SetTripStatus(ctx, tx, t.ID, entity.TripDone, clock.Now())
	})
}

func (u *Usecase) SetPosition(ctx context.Context, driverID, id string, p entity.DriverPosition) error {
	if !validID(id) {
		return tripNotFound()
	}
	if math.IsNaN(p.Latitude) || math.Abs(p.Latitude) > 90 || math.IsNaN(p.Longitude) || math.Abs(p.Longitude) > 180 ||
		!(p.Accuracy >= 0) || math.IsInf(p.Accuracy, 0) {
		return invalid("latitude", "not a position")
	}
	ok, err := u.Repo.SetPosition(ctx, id, driverID, p)
	if err != nil {
		return internal(ctx, "failed to save position", err)
	}
	if !ok {
		return badState("this trip is not on the road")
	}
	return nil
}

func (u *Usecase) Deposit(ctx context.Context, actor, id string, in entity.TripDeposit) (*entity.DeliveryTrip, error) {
	return u.change(ctx, usecase.TripActor{ID: actor, All: true}, id, func(tx *gorm.DB, t *entity.DeliveryTrip) error {
		ids, err := u.Repo.HeldCash(ctx, tx, t.ID)
		if err != nil {
			return err
		}
		return u.Cash.DepositCOD(ctx, tx, actor, entity.CODDeposit{ClientID: in.ClientID, CashAccountID: in.CashAccountID,
			PaymentIDs: ids, BranchID: t.BranchID, Amount: in.Amount, Reference: t.Number, Notes: strings.TrimSpace(t.Driver.Name + "\n" + in.Note)})
	})
}

func (u *Usecase) DriverOf(ctx context.Context, orderNo string, access usecase.OrderAccess) (usecase.OrderDriver, error) {
	var out usecase.OrderDriver
	o, err := u.Door.Get(ctx, orderNo, access)
	if err != nil {
		return out, err
	}
	if !o.WithDriver() {
		return out, nil
	}
	out.Delivery = o.Delivery
	if o.Delivery.StopStatus != entity.StopHeading && o.Delivery.StopStatus != entity.StopPending {
		return out, nil
	}
	t, err := u.Trip(ctx, usecase.TripActor{All: true}, o.Delivery.TripID)
	if err != nil {
		return usecase.OrderDriver{}, err
	}
	var points []entity.Point // still to visit, up to this order's
	home := false
	for _, s := range visits(t.Stops) {
		stop := usecase.OrderStop{Mine: s.ID == o.Delivery.StopID, Done: s.Finished(), At: s.Pin()}
		out.Stops = append(out.Stops, stop)
		if !home && !stop.Done && stop.At != nil {
			points = append(points, *stop.At)
		}
		home = home || stop.Mine
		if stop.Mine && stop.At == nil {
			points = nil // no way to a door that is not on the map
		}
	}
	p := t.Position
	if p == nil || clock.Now().Sub(p.UpdatedAt) > entity.PositionFreshFor {
		return out, nil
	}
	out.Position = p
	settings, err := u.Shipping.Settings(ctx, t.BranchID)
	if err != nil {
		return usecase.OrderDriver{}, wrap(ctx, "failed to load the store's address", err)
	}
	out.Store = pin(settings.Origin.Latitude, settings.Origin.Longitude)
	out.Passed = u.passed(ctx, t, out.Store)
	if u.Router == nil || len(points) == 0 {
		return out, nil
	}
	r, err := u.Router.Route(ctx, append([]entity.Point{{Latitude: p.Latitude, Longitude: p.Longitude}}, points...))
	if err != nil {
		outage(ctx, err)
		return out, nil
	}
	out.Way = r
	return out, nil
}
