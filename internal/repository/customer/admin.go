package customer

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

var _ repository.CustomerDirectory = (*Repository)(nil)

// listRow is a customer with what the list adds to it.
type listRow struct {
	model.Customer
	LastOrderAt *time.Time
	Points      int
	Owed        decimal.Decimal
}

const owedSQL = "COALESCE((SELECT sum(s.owed_amount) FROM store_sales s WHERE s.customer_id = c.id AND s.owed_amount > 0), 0) AS owed"

// matches finds q in the name, email or phone; 0812… also finds +62812….
func matches(db *gorm.DB, q string) *gorm.DB {
	like := func(s string) string {
		return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
	}
	cond, args := "c.name ILIKE ? OR c.email ILIKE ? OR c.phone ILIKE ?", []any{like(q), like(q), like(q)}
	if key := contact.PhoneKey(q); len(key) >= 4 && !strings.ContainsFunc(q, unicode.IsLetter) {
		cond, args = cond+" OR regexp_replace(c.phone, '[^0-9]', '', 'g') LIKE ?", append(args, like(key))
	}
	return db.Where("("+cond+")", args...)
}

func (r *Repository) ListAdmin(ctx context.Context, f entity.CustomerFilter, year int, ranges []entity.PointRange) ([]entity.CustomerRow, bool, error) {
	// The last order is read per row of the page, from the customer's index.
	q := r.db.WithContext(ctx).Table("customers c").
		Select(`c.*, COALESCE(p.points, 0) AS points, `+owedSQL+`,
	GREATEST((SELECT o.created_at FROM orders o WHERE o.customer_id = c.id ORDER BY o.created_at DESC LIMIT 1),
	         (SELECT max(s.sold_at) FROM store_sales s WHERE s.customer_id = c.id AND s.status = 'posted')) AS last_order_at`).
		Joins("LEFT JOIN customer_points p ON p.customer_id = c.id AND p.year = ?", year)
	if f.Query != "" {
		q = matches(q, f.Query)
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
		out[i] = entity.CustomerRow{Customer: *rows[i].ToEntity(), LastOrderAt: rows[i].LastOrderAt, Points: rows[i].Points,
			Owed: rows[i].Owed}
	}
	return out, hasMore, nil
}

func (r *Repository) Stats(ctx context.Context, id string) (*entity.CustomerStats, error) {
	var out entity.CustomerStats
	err := r.db.WithContext(ctx).Raw(`
SELECT o.orders, o.spent, s.store_sales, s.store_spent, s.owed, GREATEST(o.last_at, s.last_at) AS last_order_at
FROM (SELECT count(*) FILTER (WHERE status IN @sales) AS orders, COALESCE(sum(total) FILTER (WHERE status IN @sales), 0) AS spent,
             max(created_at) AS last_at
      FROM orders WHERE customer_id = @id) o,
     (SELECT count(*) AS store_sales, COALESCE(sum(total_amount - returned_amount), 0) AS store_spent, COALESCE(sum(owed_amount), 0) AS owed,
             max(sold_at) AS last_at
      FROM store_sales WHERE customer_id = @id AND status = 'posted') s`, map[string]any{"id": id, "sales": entity.SalesStatuses}).Scan(&out).Error
	return &out, err
}

func (r *Repository) Pick(ctx context.Context, search string, page, limit int) ([]entity.CustomerBalance, bool, error) {
	q := r.db.WithContext(ctx).Table("customers c").Select("c.*, " + owedSQL)
	if search != "" {
		q = matches(q, search)
	}
	var rows []listRow
	if err := q.Order("lower(c.name), c.id").Limit(limit + 1).Offset((page - 1) * limit).Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	out := make([]entity.CustomerBalance, len(rows))
	for i := range rows {
		out[i] = entity.CustomerBalance{Customer: *rows[i].ToEntity(), Owed: rows[i].Owed}
	}
	return out, more, nil
}

func (r *Repository) Balance(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.CustomerBalance, error) {
	if lock {
		// First the lock, then the sum: it must see what others just sold.
		if err := r.LockForUpdate(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	var row listRow
	res := r.conn(ctx, []*gorm.DB{tx}).Table("customers c").Select("c.*, "+owedSQL).Where("c.id = ?", id).Scan(&row)
	if res.Error == nil && res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &entity.CustomerBalance{Customer: *row.ToEntity(), Owed: row.Owed}, res.Error
}

func (r *Repository) Same(ctx context.Context, tx *gorm.DB, email, phone, exceptID string) (*entity.Customer, error) {
	q := r.conn(ctx, []*gorm.DB{tx})
	var m model.Customer
	same := q.Where("email = ?", email)
	if key := contact.PhoneKey(phone); key != "" {
		same = same.Or(keyOf+" = ?", key)
	}
	q = q.Where(same)
	if exceptID != "" {
		q = q.Where("id <> ?", exceptID)
	}
	if err := q.Order("created_at, id").Limit(1).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, c *entity.Customer) error {
	m := model.ToCustomerModel(c)
	return r.conn(ctx, []*gorm.DB{tx}).Model(&model.Customer{}).Where("id = ?", c.ID).Updates(map[string]any{"name": m.Name, "email": m.Email,
		"phone": m.Phone, "address": m.Address, "notes": m.Notes, "credit_limit": m.CreditLimit, "credit_allowed": m.CreditAllowed,
		"updated_at": gorm.Expr("now()")}).Error
}
