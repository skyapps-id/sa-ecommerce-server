package delivery

import (
	"context"
	"errors"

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
	none := &entity.Route{}
	if u.Router == nil || t.Status != entity.TripAssigned && t.Status != entity.TripOnRoad {
		return none, nil
	}
	ids, points := ahead(t.Stops)
	if len(points) == 0 {
		return none, nil
	}
	var from *entity.Point
	if t.Status == entity.TripOnRoad && t.Position != nil {
		from = &entity.Point{Latitude: t.Position.Latitude, Longitude: t.Position.Longitude}
	} else {
		s, err := u.Shipping.Settings(ctx)
		if err != nil {
			return nil, wrap(ctx, "failed to load the store's address", err)
		}
		from = pin(s.Origin.Latitude, s.Origin.Longitude)
	}
	if from == nil { // unknown: the way between the stops only
		from, points, ids = &points[0], points[1:], ids[1:]
		if len(points) == 0 {
			return none, nil
		}
	}
	r, err := u.Router.Route(ctx, append([]entity.Point{*from}, points...))
	if err != nil {
		// The map works without the line, so an outage is no error to the driver.
		if !errors.Is(err, routing.ErrNoRoute) {
			logger.WarnCtx(ctx, "no route from the routing server", "error", err)
		}
		return none, nil
	}
	for i := range r.Legs {
		r.Legs[i].StopID = ids[i]
	}
	return r, nil
}
