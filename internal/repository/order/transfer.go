package order

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
)

func (r *Repository) SetUniqueCode(ctx context.Context, tx *gorm.DB, id string, code decimal.Decimal) error {
	db := tx.WithContext(ctx)
	if err := db.Exec(`UPDATE orders SET discount = discount - unique_code + @code, total = total + unique_code - @code,
	unique_code = @code, updated_at = now() WHERE id = @id`, map[string]any{"code": code, "id": id}).Error; err != nil {
		return err
	}
	return db.Exec(`UPDATE checkouts c SET total = (SELECT sum(o.total) FROM orders o WHERE o.checkout_id = c.id)
WHERE c.id = (SELECT checkout_id FROM orders WHERE id = ?)`, id).Error
}

func (r *Repository) ExtendExpiry(ctx context.Context, tx *gorm.DB, checkoutID string, until time.Time) error {
	db := tx.WithContext(ctx)
	if err := db.Exec("UPDATE checkouts SET expires_at = ? WHERE id = ?", until, checkoutID).Error; err != nil {
		return err
	}
	return db.Exec("UPDATE orders SET expires_at = ?, updated_at = now() WHERE checkout_id = ? AND status = 'PENDING_PAYMENT'", until, checkoutID).Error
}

// underReview is an order whose transfer staff must check.
const underReview = `SELECT x.order_id FROM bank_transfers t JOIN payments p ON p.id = t.payment_id AND p.status = 'pending'
	JOIN payment_orders x ON x.payment_id = t.payment_id WHERE t.status = 'submitted'`

func (r *Repository) CountTransferReviews(ctx context.Context, limit int) (int, error) {
	var n int
	err := r.db.WithContext(ctx).Raw(`
SELECT count(*) FROM (SELECT 1 FROM orders o WHERE o.id IN (`+underReview+`) AND `+branch.Cond(ctx, "o.branch_id")+` LIMIT ?) x`, limit).Scan(&n).Error
	return n, err
}

var amountText = regexp.MustCompile(`^(?i:rp)?\.?\s*([0-9][0-9.,\s]{2,18})$`)

// amountIn reads a search as rupiah: 149877, 149.877 or Rp 149.877.
func amountIn(query string) (decimal.Decimal, bool) {
	m := amountText.FindStringSubmatch(strings.TrimSpace(query))
	if m == nil {
		return decimal.Zero, false
	}
	d, err := decimal.NewFromString(strings.NewReplacer(".", "", ",", "", " ", "").Replace(m[1]))
	return d, err == nil && len(d.String()) <= 15
}

// loadRequests adds what the shopper waits for the store to answer.
func (r *Repository) loadRequests(db *gorm.DB, orders []*entity.Order) error {
	if err := r.loadCancelRequests(db, orders); err != nil || len(orders) == 0 {
		return err
	}
	byID := make(map[string]*entity.Order, len(orders))
	ids := make([]string, len(orders))
	for i, o := range orders {
		ids[i], byID[o.ID] = o.ID, o
	}
	var found []string
	if err := db.Raw("SELECT o.id FROM orders o WHERE o.id IN ? AND o.id IN ("+underReview+")", ids).Scan(&found).Error; err != nil {
		return err
	}
	for _, id := range found {
		byID[id].TransferReview = true
	}
	return nil
}
