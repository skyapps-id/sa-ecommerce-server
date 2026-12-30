package delivery

import (
	"slices"
	"testing"

	"sa-ecommerce/server/internal/entity"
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
