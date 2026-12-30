package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// ReviewUsecase is product reviews (RFC 0016).
type ReviewUsecase interface {
	Settings(ctx context.Context) (*entity.ReviewSettings, error)
	SaveSettings(ctx context.Context, in entity.ReviewSettings) (*entity.ReviewSettings, error)

	// ListPublic is a product's visible reviews; none while reviews are off.
	ListPublic(ctx context.Context, f entity.ReviewFilter) (rows []entity.ProductReview, hasMore bool, err error)
	// OfOrders is what the orders' shopper wrote, by order item id; enabled is
	// false, without reviews, while reviews are off.
	OfOrders(ctx context.Context, orders ...entity.Order) (reviews map[string]entity.ProductReview, enabled bool, err error)
	// Write adds or changes the shopper's review of an item of a completed order.
	Write(ctx context.Context, orderNo string, access OrderAccess, in ReviewInput) (*entity.ProductReview, error)

	List(ctx context.Context, f entity.ReviewFilter) (rows []entity.ProductReview, hasMore bool, err error)
	SetHidden(ctx context.Context, id string, hidden bool) (*entity.ProductReview, error)
	// Reply answers publicly; an empty reply takes the answer away.
	Reply(ctx context.Context, id, reply string) (*entity.ProductReview, error)
}

type ReviewInput struct {
	VariantID string
	Rating    int
	Comment   string
}
