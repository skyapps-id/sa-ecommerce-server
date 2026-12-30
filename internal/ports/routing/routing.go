// Package routing finds the way along the roads between places (RFC 0023 §8).
package routing

import (
	"context"
	"errors"

	"sa-ecommerce/server/internal/entity"
)

// ErrNoRoute means no road joins the places: asking again will not help.
var ErrNoRoute = errors.New("no road between these places")

type Router interface {
	// Route visits points in the order given: one leg between each two.
	Route(ctx context.Context, points []entity.Point) (*entity.Route, error)
}
