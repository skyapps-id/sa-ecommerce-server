package usecase

import (
	"context"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/shipping"
)

// ShippingUsecase holds each branch's delivery settings and quotes every way to
// send an order: provider couriers, the store's own courier, and pick-up.
type ShippingUsecase interface {
	// Settings are those of a branch, "" the head office. The couriers offered
	// come along, but are the same in every branch: SaveSettings leaves them.
	Settings(ctx context.Context, branchID string) (*entity.ShippingSettings, error)
	SaveSettings(ctx context.Context, branchID string, in entity.ShippingSettings) (*entity.ShippingSettings, error)
	// Couriers are the provider couriers offered, "provider:code".
	Couriers(ctx context.Context) ([]string, error)
	SaveCouriers(ctx context.Context, codes []string) ([]string, error)
	// ProviderCouriers are the couriers of every carrier in use.
	ProviderCouriers() []entity.Courier
	// Options quotes delivery from a branch to dest (nil: only pick-up applies) for a parcel
	// of weightGram worth value. A provider outage leaves its couriers out
	// rather than failing.
	Options(ctx context.Context, branchID string, dest *shipping.Location, weightGram int, value decimal.Decimal) ([]entity.ShippingRate, error)
}
