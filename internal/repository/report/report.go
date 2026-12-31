// Package report reads sales figures for the admin dashboard.
package report

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
)

var _ repository.ReportRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func salesStatuses() []string {
	out := make([]string, len(entity.SalesStatuses))
	for i, s := range entity.SalesStatuses {
		out[i] = string(s)
	}
	return out
}

func (r *Repository) SalesByDay(ctx context.Context, from, to time.Time, tz string) ([]entity.SalesDay, error) {
	var rows []struct {
		Day     string
		Revenue decimal.Decimal
		Orders  int
		Items   int
	}
	err := r.db.WithContext(ctx).Raw(scoped(ctx, `
SELECT to_char(o.paid_at AT TIME ZONE ?, 'YYYY-MM-DD') AS day,
       SUM(o.total)               AS revenue,
       COUNT(*)                   AS orders,
       COALESCE(SUM(i.units), 0)  AS items
FROM orders o
LEFT JOIN LATERAL (SELECT SUM(quantity) AS units FROM order_items WHERE order_id = o.id) i ON true
WHERE o.status IN ? AND o.paid_at >= ? AND o.paid_at < ? AND {in o.branch_id}
GROUP BY 1
ORDER BY 1`), tz, salesStatuses(), from, to).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]entity.SalesDay, len(rows))
	for i, row := range rows {
		out[i] = entity.SalesDay{Date: row.Day, SalesTotals: entity.SalesTotals{
			Revenue: row.Revenue, Orders: row.Orders, Items: row.Items}}
	}
	return out, nil
}

func (r *Repository) TopProducts(ctx context.Context, from, to time.Time, limit int) ([]entity.TopProduct, error) {
	var rows []struct {
		ProductID string
		Name      string
		Slug      string
		ImageURL  string
		Quantity  int
		Revenue   decimal.Decimal
	}
	err := r.db.WithContext(ctx).Raw(scoped(ctx, `
SELECT i.product_id::text                                                  AS product_id,
       (array_agg(i.product_name ORDER BY o.paid_at DESC))[1]              AS name,
       (array_agg(i.product_slug ORDER BY o.paid_at DESC))[1]              AS slug,
       COALESCE((array_agg(i.image_url ORDER BY o.paid_at DESC))[1], '')   AS image_url,
       SUM(i.quantity)                                                     AS quantity,
       SUM(i.line_total - d.off)                                           AS revenue
FROM order_items i
JOIN orders o ON o.id = i.order_id`+itemDiscount+`
WHERE o.status IN ? AND o.paid_at >= ? AND o.paid_at < ? AND {in o.branch_id}
GROUP BY i.product_id
ORDER BY quantity DESC, revenue DESC, name
LIMIT ?`), salesStatuses(), from, to, limit).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]entity.TopProduct, len(rows))
	for i, row := range rows {
		out[i] = entity.TopProduct(row)
	}
	return out, nil
}
