package delivery

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/routing"
	"sa-ecommerce/server/internal/ports/usecase"
)

func TestAhead(t *testing.T) {
	stop := func(id string, status entity.StopStatus, lat *float64) entity.DeliveryStop {
		a := &entity.OrderAddress{Latitude: lat}
		if lat != nil {
			a.Longitude = new(107.6)
		}
		return entity.DeliveryStop{ID: id, Status: status, Order: &entity.Order{Address: a}}
	}
	ids, points := ahead([]entity.DeliveryStop{
		stop("done", entity.StopDelivered, new(-6.1)), stop("second", entity.StopPending, new(-6.2)), stop("no pin", entity.StopPending, nil),
		stop("now", entity.StopHeading, new(-6.4)), stop("failed", entity.StopFailed, new(-6.5)), {ID: "no order", Status: entity.StopPending},
	})
	if !slices.Equal(ids, []string{"now", "second"}) || len(points) != 2 || points[0].Latitude != -6.4 {
		t.Fatalf("ahead = %v %v", ids, points)
	}
}

type fakeRepo struct {
	repository.DeliveryRepository
	trip entity.DeliveryTrip
}

func (f fakeRepo) Trip(context.Context, string) (*entity.DeliveryTrip, error) {
	t := f.trip
	t.Stops = slices.Clone(t.Stops)
	return &t, nil
}

type fakeOrders struct {
	repository.OrderRepository
	byID map[string]*entity.Order
}

func (f fakeOrders) ForTrips(context.Context, []string) (map[string]*entity.Order, error) {
	return f.byID, nil
}

type fakeShipping struct{ entity.ShippingSettings }

func (f fakeShipping) Settings(context.Context, string) (*entity.ShippingSettings, error) {
	return &f.ShippingSettings, nil
}

// fakeRouter knows no roads north of the equator.
type fakeRouter struct{ down bool }

func (f fakeRouter) Route(_ context.Context, points []entity.Point) (*entity.Route, error) {
	if f.down {
		return nil, errors.New("down")
	}
	if points[0].Latitude > 0 {
		return nil, routing.ErrNoRoute
	}
	return &entity.Route{Line: points, Legs: make([]entity.RouteLeg, len(points)-1)}, nil
}

func TestRouteStart(t *testing.T) {
	driver, store := entity.DriverPosition{Latitude: -6.8, Longitude: 107}, entity.ShippingSettings{}
	store.Origin.Latitude, store.Origin.Longitude = new(-6.9), new(107.6)
	abroad := entity.DriverPosition{Latitude: 3, Longitude: 98}
	for _, c := range []struct {
		name      string
		status    entity.TripStatus
		at        *entity.DriverPosition
		down      bool
		start     float64
		fromStore bool
	}{
		{"driver", entity.TripOnRoad, &driver, false, -6.8, false},
		{"not left", entity.TripAssigned, nil, false, -6.9, true},
		{"off the map", entity.TripOnRoad, &abroad, false, -6.9, true},
		{"outage", entity.TripOnRoad, &driver, true, 0, false},
		{"done", entity.TripDone, &driver, false, 0, false},
	} {
		trip := entity.DeliveryTrip{Status: c.status, Position: c.at, Stops: []entity.DeliveryStop{{ID: "s", OrderID: "o", Status: entity.StopPending}}}
		u := NewUsecase(Deps{Repo: fakeRepo{trip: trip}, Router: fakeRouter{c.down}, Shipping: fakeShipping{store},
			Orders: fakeOrders{byID: map[string]*entity.Order{"o": {Address: &entity.OrderAddress{Latitude: new(-6.5), Longitude: new(107.5)}}}}})
		r, err := u.Route(context.Background(), usecase.TripActor{All: true}, "01a2c8eb-4ac5-723e-9b79-4e0a51c5e9df")
		if err != nil {
			t.Fatal(c.name, err)
		}
		if (r.Store != nil) != (c.status != entity.TripDone) {
			t.Errorf("%s: store %v", c.name, r.Store)
		}
		if c.start == 0 {
			if len(r.Line) != 0 {
				t.Errorf("%s: %+v", c.name, r)
			}
			continue
		}
		if r.Line[0].Latitude != c.start || r.FromStore != c.fromStore || r.Legs[0].StopID != "s" {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}

type fakeDoor struct {
	usecase.DoorOrders
	order *entity.Order
}

func (f fakeDoor) Get(context.Context, string, usecase.OrderAccess) (*entity.Order, error) {
	return f.order, nil
}

// A shopper sees the driver, the way past the stops before theirs, and their
// place among them until their own stop is finished.
func TestDriverOf(t *testing.T) {
	const trip = "01a2c8eb-4ac5-723e-9b79-4e0a51c5e9df"
	now := time.Now()
	store := entity.ShippingSettings{}
	store.Origin.Latitude, store.Origin.Longitude = new(-6.9), new(107.6)
	fresh := entity.DriverPosition{Latitude: -6.8, Longitude: 107, UpdatedAt: now}
	old, abroad := fresh, fresh
	old.UpdatedAt = now.Add(-entity.PositionFreshFor - time.Minute)
	abroad.Latitude = 3
	pinned := func(lat float64) *entity.OrderAddress {
		return &entity.OrderAddress{Latitude: new(lat), Longitude: new(107.5)}
	}
	for _, c := range []struct {
		name    string
		stop    entity.StopStatus
		at      entity.DriverPosition
		address *entity.OrderAddress
		down    bool
		sees    bool
		place   int
		way     []float64
	}{
		{"heading here", entity.StopHeading, fresh, pinned(-6.5), false, true, 1, []float64{-6.8, -6.5}},
		{"other stops first", entity.StopPending, fresh, pinned(-6.5), false, true, 2, []float64{-6.8, -6.3, -6.5}},
		{"not delivered", entity.StopFailed, fresh, pinned(-6.5), false, false, -1, nil},
		{"old position", entity.StopHeading, old, pinned(-6.5), false, false, 1, nil},
		{"no pin", entity.StopHeading, fresh, &entity.OrderAddress{}, false, true, 1, nil},
		{"no pin, waiting", entity.StopPending, fresh, &entity.OrderAddress{}, false, true, 2, nil},
		{"off the map", entity.StopHeading, abroad, pinned(-6.5), false, true, 1, nil},
		{"outage", entity.StopHeading, fresh, pinned(-6.5), true, true, 1, nil},
	} {
		mine := &entity.Order{Status: entity.OrderShipped, Address: c.address,
			Delivery: &entity.OrderDelivery{TripID: trip, TripStatus: entity.TripOnRoad, StopID: "mine", StopStatus: c.stop}}
		first := entity.StopPending
		if c.stop == entity.StopPending {
			first = entity.StopHeading
		}
		u := NewUsecase(Deps{Repo: fakeRepo{trip: entity.DeliveryTrip{Status: entity.TripOnRoad, Position: &c.at, Stops: []entity.DeliveryStop{
			{ID: "mine", OrderID: "mine", Status: c.stop}, {ID: "last", OrderID: "last", Status: entity.StopPending},
			{ID: "first", OrderID: "first", Status: first}, {ID: "done", OrderID: "done", Status: entity.StopDelivered, FinishedAt: &now}}}},
			Orders: fakeOrders{byID: map[string]*entity.Order{"mine": mine, "last": {Address: pinned(-6.4)}, "first": {Address: pinned(-6.3)},
				"done": {Address: pinned(-6.2)}}},
			Door: fakeDoor{order: mine}, Shipping: fakeShipping{store}, Router: fakeRouter{c.down}})
		d, err := u.DriverOf(context.Background(), "x", usecase.OrderAccess{})
		if err != nil {
			t.Fatal(c.name, err)
		}
		var way []float64
		if d.Way != nil {
			for _, p := range d.Way.Line {
				way = append(way, p.Latitude)
			}
		}
		place := slices.IndexFunc(d.Stops, func(s usecase.OrderStop) bool { return s.Mine })
		// The store, the finished stop, the driver.
		if roads := c.sees && !c.down; roads != (len(d.Passed) == 3) || (d.Store != nil) != c.sees {
			t.Errorf("%s: passed %v from %v", c.name, d.Passed, d.Store)
		}
		if d.Delivery == nil || (d.Position != nil) != c.sees || place != c.place || !slices.Equal(way, c.way) {
			t.Errorf("%s: %+v, place %d, way %v", c.name, d, place, way)
		}
	}
}

// The passed way: the store, the finished stops as they were visited, the driver.
func TestPassed(t *testing.T) {
	early, late := time.Now().Add(-time.Hour), time.Now()
	store := entity.ShippingSettings{}
	store.Origin.Latitude, store.Origin.Longitude = new(-6.9), new(107.6)
	stop := func(id string, status entity.StopStatus, at *time.Time) entity.DeliveryStop {
		return entity.DeliveryStop{ID: id, OrderID: id, Status: status, FinishedAt: at}
	}
	at := func(lat float64) *entity.Order {
		return &entity.Order{Address: &entity.OrderAddress{Latitude: new(lat), Longitude: new(107.5)}}
	}
	trip := entity.DeliveryTrip{Status: entity.TripOnRoad, Position: &entity.DriverPosition{Latitude: -6.8, Longitude: 107},
		Stops: []entity.DeliveryStop{stop("a", entity.StopDelivered, &late), stop("b", entity.StopFailed, &early), stop("c", entity.StopHeading, nil)}}
	route := func(down bool) *entity.Route {
		u := NewUsecase(Deps{Repo: fakeRepo{trip: trip}, Router: fakeRouter{down}, Shipping: fakeShipping{store},
			Orders: fakeOrders{byID: map[string]*entity.Order{"a": at(-6.1), "b": at(-6.2), "c": at(-6.3)}}})
		r, err := u.Route(context.Background(), usecase.TripActor{All: true}, "01a2c8eb-4ac5-723e-9b79-4e0a51c5e9df")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	var lats []float64
	for _, p := range route(false).Passed {
		lats = append(lats, p.Latitude)
	}
	if !slices.Equal(lats, []float64{-6.9, -6.2, -6.1, -6.8}) {
		t.Fatalf("passed = %v", lats)
	}
	if p := route(true).Passed; p != nil {
		t.Fatalf("outage = %v", p)
	}
	trip.Position = nil
	if p := route(false).Passed; p != nil {
		t.Fatalf("no position = %v", p)
	}
}
