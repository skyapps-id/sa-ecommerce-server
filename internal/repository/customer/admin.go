package customer

import (
	"context"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

var _ repository.CustomerDirectory = (*Repository)(nil)

// listRow is a customer with what the list adds to it.
type listRow struct {
	model.Customer
	LastOrderAt *time.Time
	Points      int
}

func (r *Repository) ListAdmin(ctx context.Context, f entity.CustomerFilter, year int, ranges []entity.PointRange) ([]entity.CustomerRow, bool, error) {
	// The last order is read per row of the page, from the customer's index.
	q := r.db.WithContext(ctx).Table("customers c").
		Select(`c.*, COALESCE(p.points, 0) AS points,
	(SELECT o.created_at FROM orders o WHERE o.customer_id = c.id ORDER BY o.created_at DESC LIMIT 1) AS last_order_at`).
		Joins("LEFT JOIN customer_points p ON p.customer_id = c.id AND p.year = ?", year)
	if f.Query != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(f.Query) + "%"
		q = q.Where("c.name ILIKE ? OR c.email ILIKE ? OR c.phone ILIKE ?", like, like, like)
	}
	if len(ranges) > 0 {
		var conds []string
		var args []any
		for _, g := range ranges {
			cond := "COALESCE(p.points, 0) >= ?"
			args = append(args, g.Min)
			if g.Max != nil {
				cond += " AND COALESCE(p.points, 0) < ?"
				args = append(args, *g.Max)
			}
			conds = append(conds, "("+cond+")")
		}
		q = q.Where("("+strings.Join(conds, " OR ")+")", args...)
	}
	var rows []listRow
	if err := q.Order("c.created_at DESC, c.id DESC").Limit(f.Limit + 1).Offset((f.Page - 1) * f.Limit).
		Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	hasMore := len(rows) > f.Limit
	if hasMore {
		rows = rows[:f.Limit]
	}
	out := make([]entity.CustomerRow, len(rows))
	for i := range rows {
		out[i] = entity.CustomerRow{Customer: *rows[i].ToEntity(), LastOrderAt: rows[i].LastOrderAt, Points: rows[i].Points}
	}
	return out, hasMore, nil
}

func (r *Repository) Stats(ctx context.Context, id string) (*entity.CustomerStats, error) {
	var row struct {
		Orders      int
		Spent       decimal.Decimal
		LastOrderAt *time.Time
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT count(*) FILTER (WHERE status IN ?) AS orders, COALESCE(sum(total) FILTER (WHERE status IN ?), 0) AS spent,
       max(created_at) AS last_order_at
FROM orders WHERE customer_id = ?`, entity.SalesStatuses, entity.SalesStatuses, id).Scan(&row).Error; err != nil {
		return nil, err
	}
	return &entity.CustomerStats{Orders: row.Orders, Spent: row.Spent, LastOrderAt: row.LastOrderAt}, nil
}
