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

// between are the arguments of the dashboard's queries.
func between(from, to time.Time, channel entity.SalesChannel) map[string]any {
	return map[string]any{"start": from, "end": to, "sales": salesStatuses(), "channel": string(channel)}
}

func (r *Repository) SalesByDay(ctx context.Context, from, to time.Time, tz string, channel entity.SalesChannel) ([]entity.SalesDay, error) {
	var rows []struct {
		Day     string
		Revenue decimal.Decimal
		Orders  int
		Items   int
	}
	in := between(from, to, channel)
	in["tz"] = tz
	err := r.db.WithContext(ctx).Raw(scoped(ctx, `
SELECT to_char(x.sold_at AT TIME ZONE CAST(@tz AS text), 'YYYY-MM-DD') AS day,
       SUM(x.total)                     AS revenue,
       SUM(x.orders)                    AS orders,
       round(COALESCE(SUM(x.units), 0)) AS items
FROM `+costedRows("@start", "@end")+` x
GROUP BY 1
ORDER BY 1`), in).Scan(&rows).Error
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

func (r *Repository) TopProducts(ctx context.Context, from, to time.Time, channel entity.SalesChannel, limit int) ([]entity.TopProduct, error) {
	var rows []struct {
		ProductID string
		Name      string
		Slug      string
		ImageURL  string
		Quantity  int
		Revenue   decimal.Decimal
	}
	in := between(from, to, channel)
	in["limit"] = limit
	err := r.db.WithContext(ctx).Raw(scoped(ctx, `
SELECT x.product_id::text                                  AS product_id,
       (array_agg(x.name ORDER BY x.sold_at DESC))[1]      AS name,
       (array_agg(x.slug ORDER BY x.sold_at DESC))[1]      AS slug,
       COALESCE((array_agg(x.image_url ORDER BY x.sold_at DESC) FILTER (WHERE x.image_url IS NOT NULL))[1],
                (SELECT url FROM product_images WHERE product_id = x.product_id ORDER BY sort_order LIMIT 1), '') AS image_url,
       round(SUM(x.qty))                                   AS quantity,
       SUM(x.sales)                                        AS revenue
FROM `+itemRows("@start", "@end")+` x
GROUP BY x.product_id
HAVING SUM(x.qty) > 0
ORDER BY SUM(x.qty) DESC, revenue DESC, name
LIMIT @limit`), in).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]entity.TopProduct, len(rows))
	for i, row := range rows {
		out[i] = entity.TopProduct(row)
	}
	return out, nil
}
