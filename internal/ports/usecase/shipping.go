package usecase

import (
	"context"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/shipping"
)

// ShippingUsecase holds the store's delivery settings and quotes every way to
// send an order: provider couriers, the store's own courier, and pick-up.
type ShippingUsecase interface {
	Settings(ctx context.Context) (*entity.ShippingSettings, error)
	SaveSettings(ctx context.Context, in entity.ShippingSettings) (*entity.ShippingSettings, error)
	// ProviderCouriers are the couriers the configured provider can quote.
	ProviderCouriers() []entity.Courier
	// Options quotes delivery to dest (nil: only pick-up applies) for a parcel
	// of weightGram worth value. A provider outage leaves its couriers out
	// rather than failing.
	Options(ctx context.Context, dest *shipping.Location, weightGram int, value decimal.Decimal) ([]entity.ShippingRate, error)
}
