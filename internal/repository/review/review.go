// Package review stores product reviews (RFC 0016). A trigger keeps the
// rating totals per product.
package review

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.ReviewRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Save(ctx context.Context, v *entity.ProductReview) error {
	return r.db.WithContext(ctx).Exec(`
INSERT INTO product_reviews (id, order_item_id, product_id, rating, comment, created_at, updated_at)
VALUES (@id, @item, @product, @rating, @comment, @now, @now)
ON CONFLICT (order_item_id) DO UPDATE
    SET rating = EXCLUDED.rating, comment = EXCLUDED.comment, updated_at = EXCLUDED.updated_at`,
		map[string]any{"id": utils.NewID(), "item": v.OrderItemID, "product": v.ProductID,
			"rating": v.Rating, "comment": v.Comment, "now": clock.Now()}).Error
}

// query reads reviews with what their order knows about them.
func (r *Repository) query(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Table("product_reviews r").
		Select(`r.*, o.contact_name AS author_name, o.order_no, i.variant_label, i.product_name, i.image_url`).
		Joins("JOIN order_items i ON i.id = r.order_item_id").
		Joins("JOIN orders o ON o.id = i.order_id")
}

func (r *Repository) ByOrders(ctx context.Context, orderIDs []string) (map[string]entity.ProductReview, error) {
	out := map[string]entity.ProductReview{}
	if len(orderIDs) == 0 {
		return out, nil
	}
	var rows []entity.ProductReview
	if err := r.query(ctx).Where("i.order_id IN ?", orderIDs).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, v := range rows {
		out[v.OrderItemID] = v
	}
	return out, nil
}

func (r *Repository) FindByID(ctx context.Context, id string) (*entity.ProductReview, error) {
	var rows []entity.ProductReview
	if err := r.query(ctx).Where("r.id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &rows[0], nil
}

// List fetches limit+1 rows to report hasMore without a count.
func (r *Repository) List(ctx context.Context, f entity.ReviewFilter) ([]entity.ProductReview, bool, error) {
	q := r.query(ctx)
	if f.ProductID != "" {
		q = q.Where("r.product_id = ?", f.ProductID)
	}
	if len(f.Ratings) > 0 {
		q = q.Where("r.rating IN ?", f.Ratings)
	}
	// Both statuses together are no filter.
	if len(f.Statuses) == 1 {
		if f.Statuses[0] == entity.ReviewHidden {
			q = q.Where("r.is_hidden")
		} else {
			q = q.Where("NOT r.is_hidden")
		}
	}
	if f.Query != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(f.Query) + "%"
		q = q.Where("i.product_name ILIKE ? OR o.contact_name ILIKE ? OR r.comment ILIKE ? OR o.order_no ILIKE ?",
			like, like, like, like)
	}
	switch f.Sort {
	case entity.ReviewHighest:
		q = q.Order("r.rating DESC")
	case entity.ReviewLowest:
		q = q.Order("r.rating")
	}
	var rows []entity.ProductReview
	if err := q.Order("r.created_at DESC, r.id DESC").Limit(f.Limit + 1).Offset((f.Page - 1) * f.Limit).
		Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	if len(rows) > f.Limit {
		return rows[:f.Limit], true, nil
	}
	return rows, false, nil
}

func (r *Repository) SetHidden(ctx context.Context, id string, hidden bool) error {
	return r.db.WithContext(ctx).Exec("UPDATE product_reviews SET is_hidden = ? WHERE id = ?", hidden, id).Error
}

func (r *Repository) SetReply(ctx context.Context, id, reply string, at time.Time) error {
	var repliedAt *time.Time
	if reply != "" {
		repliedAt = &at
	}
	return r.db.WithContext(ctx).
		Exec("UPDATE product_reviews SET reply = ?, replied_at = ? WHERE id = ?", reply, repliedAt, id).Error
}
