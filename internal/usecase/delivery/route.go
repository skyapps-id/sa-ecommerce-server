package delivery

import (
	"context"
	"errors"
	"math"
	"slices"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/routing"
	"sa-ecommerce/server/internal/ports/usecase"
)

func pin(lat, lng *float64) *entity.Point {
	if lat == nil || lng == nil {
		return nil
	}
	return &entity.Point{Latitude: *lat, Longitude: *lng}
}

// ahead are the stops still to visit that have a map pin: the one the driver
// heads to, then the others in their order.
func ahead(stops []entity.DeliveryStop) (ids []string, points []entity.Point) {
	for _, status := range []entity.StopStatus{entity.StopHeading, entity.StopPending} {
		for _, s := range stops {
			if s.Status != status || s.Order == nil || s.Order.Address == nil {
				continue
			}
			if p := pin(s.Order.Address.Latitude, s.Order.Address.Longitude); p != nil {
				ids, points = append(ids, s.ID), append(points, *p)
			}
		}
	}
	return ids, points
}

func (u *Usecase) Route(ctx context.Context, actor usecase.TripActor, id string) (*entity.Route, error) {
	t, err := u.Trip(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if t.Status != entity.TripAssigned && t.Status != entity.TripOnRoad {
		return &entity.Route{}, nil
	}
	s, err := u.Shipping.Settings(ctx)
	if err != nil {
		return nil, wrap(ctx, "failed to load the store's address", err)
	}
	store := pin(s.Origin.Latitude, s.Origin.Longitude)
	r := u.way(ctx, t, store)
	r.Store = store
	if !r.FromStore {
		r.Passed = u.passed(ctx, t, store)
	}
	return r, nil
}

// passed is the way from the store past the finished stops to the driver.
func (u *Usecase) passed(ctx context.Context, t *entity.DeliveryTrip, store *entity.Point) []entity.Point {
	if u.Router == nil || t.Status != entity.TripOnRoad || t.Position == nil {
		return nil
	}
	points := behind(t.Stops)
	if store != nil {
		points = append([]entity.Point{*store}, points...)
	}
	if len(points) == 0 {
		return nil
	}
	r, err := u.Router.Route(ctx, append(points, entity.Point{Latitude: t.Position.Latitude, Longitude: t.Position.Longitude}))
	if err != nil {
		return outage(ctx, err).Line
	}
	return r.Line
}

// behind are the finished stops with a map pin, in the order they were visited.
func behind(stops []entity.DeliveryStop) []entity.Point {
	var done []entity.DeliveryStop
	for _, s := range stops {
		if s.Finished() && s.FinishedAt != nil && s.Order != nil && s.Order.Address != nil {
			done = append(done, s)
		}
	}
	slices.SortFunc(done, func(a, b entity.DeliveryStop) int { return a.FinishedAt.Compare(*b.FinishedAt) })
	var points []entity.Point
	for _, s := range done {
		if p := pin(s.Order.Address.Latitude, s.Order.Address.Longitude); p != nil {
			points = append(points, *p)
		}
	}
	return points
}

// way is empty when there is none to show.
func (u *Usecase) way(ctx context.Context, t *entity.DeliveryTrip, store *entity.Point) *entity.Route {
	ids, points := ahead(t.Stops)
	if u.Router == nil || len(points) == 0 {
		return &entity.Route{}
	}
	if t.Status == entity.TripOnRoad && t.Position != nil {
		r, err := u.Router.Route(ctx, append([]entity.Point{{Latitude: t.Position.Latitude, Longitude: t.Position.Longitude}}, points...))
		if err == nil {
			return withStops(r, ids)
		}
		if !errors.Is(err, routing.ErrNoRoute) {
			return outage(ctx, err)
		}
		// The driver is where the server knows no roads: show the way from the store.
	}
	if store != nil {
		points = append([]entity.Point{*store}, points...)
	} else { // unknown: the way between the stops only
		ids = ids[1:]
	}
	if len(points) < 2 {
		return &entity.Route{}
	}
	r, err := u.Router.Route(ctx, points)
	if err != nil {
		return outage(ctx, err)
	}
	r.FromStore = store != nil
	return withStops(r, ids)
}

// outage is an empty route: the map works without the line, so it is no error
// to the driver.
func outage(ctx context.Context, err error) *entity.Route {
	if !errors.Is(err, routing.ErrNoRoute) {
		logger.WarnCtx(ctx, "no route from the routing server", "error", err)
	}
	return &entity.Route{}
}

func withStops(r *entity.Route, ids []string) *entity.Route {
	for i := range r.Legs {
		r.Legs[i].StopID = ids[i]
	}
	return r
}

func (u *Usecase) Pin(ctx context.Context, actor usecase.TripActor, id, stopID string, p entity.Point) (*entity.DeliveryTrip, error) {
	// The bounds of Indonesia, as for the store's own pin.
	if math.IsNaN(p.Latitude) || p.Latitude < -11.5 || p.Latitude > 6.5 {
		return nil, invalid("latitude", "outside Indonesia")
	}
	if math.IsNaN(p.Longitude) || p.Longitude < 94.5 || p.Longitude > 141.5 {
		return nil, invalid("longitude", "outside Indonesia")
	}
	t, err := u.Trip(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	s := t.Stop(stopID)
	if s == nil {
		return nil, tripNotFound()
	}
	if t.Status != entity.TripAssigned && t.Status != entity.TripOnRoad || s.Status == entity.StopDelivered {
		return nil, badState("this stop is finished")
	}
	if err := u.Repo.PinOrder(ctx, s.OrderID, p); err != nil {
		return nil, internal(ctx, "failed to save a map pin", err)
	}
	return u.Trip(ctx, actor, id)
}
