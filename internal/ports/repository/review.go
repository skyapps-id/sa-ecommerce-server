package repository

import (
	"context"
	"time"

	"sa-ecommerce/server/internal/entity"
)

type ReviewRepository interface {
	// Save inserts the item's review, or changes its rating and comment.
	Save(ctx context.Context, r *entity.ProductReview) error
	// ByOrders returns the reviews of these orders' items, by order item id.
	ByOrders(ctx context.Context, orderIDs []string) (map[string]entity.ProductReview, error)
	// FindByID gives ErrRecordNotFound when missing.
	FindByID(ctx context.Context, id string) (*entity.ProductReview, error)
	List(ctx context.Context, f entity.ReviewFilter) (rows []entity.ProductReview, hasMore bool, err error)
	SetHidden(ctx context.Context, id string, hidden bool) error
	// SetReply with an empty reply removes it.
	SetReply(ctx context.Context, id, reply string, at time.Time) error
}
