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

func (f fakeShipping) Settings(context.Context) (*entity.ShippingSettings, error) {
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

func (f fakeRepo) Position(context.Context, string) (*entity.DriverPosition, error) {
	return f.trip.Position, nil
}

// A shopper sees the driver and the way only while the driver heads to them.
func TestDriverOf(t *testing.T) {
	fresh := entity.DriverPosition{Latitude: -6.8, Longitude: 107, UpdatedAt: time.Now()}
	old, abroad := fresh, fresh
	old.UpdatedAt = time.Now().Add(-entity.PositionFreshFor - time.Minute)
	abroad.Latitude = 3
	pinned := &entity.OrderAddress{Latitude: new(-6.5), Longitude: new(107.5)}
	for _, c := range []struct {
		name     string
		stop     entity.StopStatus
		at       entity.DriverPosition
		address  *entity.OrderAddress
		down     bool
		sees, on bool
	}{
		{"heading here", entity.StopHeading, fresh, pinned, false, true, true},
		{"other stops first", entity.StopPending, fresh, pinned, false, false, false},
		{"old position", entity.StopHeading, old, pinned, false, false, false},
		{"no pin", entity.StopHeading, fresh, &entity.OrderAddress{}, false, true, false},
		{"off the map", entity.StopHeading, abroad, pinned, false, true, false},
		{"outage", entity.StopHeading, fresh, pinned, true, true, false},
	} {
		o := &entity.Order{Status: entity.OrderShipped, Address: c.address,
			Delivery: &entity.OrderDelivery{TripStatus: entity.TripOnRoad, StopStatus: c.stop}}
		u := NewUsecase(Deps{Repo: fakeRepo{trip: entity.DeliveryTrip{Position: &c.at}}, Door: fakeDoor{order: o}, Router: fakeRouter{c.down}})
		d, err := u.DriverOf(context.Background(), "x", usecase.OrderAccess{})
		if err != nil || d.Delivery == nil || (d.Position != nil) != c.sees || (d.Way != nil) != c.on {
			t.Errorf("%s: %+v, %v", c.name, d, err)
		}
	}
}
