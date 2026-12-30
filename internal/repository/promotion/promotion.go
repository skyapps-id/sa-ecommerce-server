// Package promotion stores promotions and vouchers and counts their use (RFC 0018).
package promotion

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.PromotionRepository = (*Repository)(nil)

const (
	// maxAutos bounds what every cart is checked against.
	maxAutos = 200
	// maxOffers is how many vouchers a shopper is shown.
	maxOffers = 50
	// maxCodeCount bounds counting a promotion's codes in the list.
	maxCodeCount = 1000
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) conn(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

// stateSQL is entity.Promotion.State in SQL; @now is the time.
const stateSQL = `CASE
	WHEN p.status = 'draft' THEN 'draft'
	WHEN p.status = 'ended' OR p.ends_at <= @now THEN 'ended'
	WHEN p.status = 'paused' THEN 'paused'
	WHEN p.starts_at > @now THEN 'scheduled'
	ELSE 'live' END`

func (r *Repository) List(ctx context.Context, f entity.PromotionFilter, now time.Time) ([]entity.Promotion, bool, error) {
	where := []string{"true"}
	args := map[string]any{"now": now, "codes": maxCodeCount, "limit": f.Limit + 1, "offset": (f.Page - 1) * f.Limit}
	if len(f.States) > 0 {
		where = append(where, stateSQL+" IN @states")
		args["states"] = f.States
	}
	if len(f.Kinds) > 0 {
		where = append(where, "p.kind IN @kinds")
		args["kinds"] = f.Kinds
	}
	if f.Query != "" {
		esc := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(f.Query)
		where = append(where, `(p.name ILIKE @like OR EXISTS (
	SELECT 1 FROM promotion_vouchers v WHERE v.promotion_id = p.id AND v.code LIKE @code))`)
		args["like"], args["code"] = "%"+esc+"%", strings.ToUpper(esc)+"%"
	}
	var rows []struct {
		model.Promotion
		FirstCode    string
		VoucherCount int
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT p.*, COALESCE((SELECT v.code FROM promotion_vouchers v WHERE v.promotion_id = p.id ORDER BY v.created_at, v.id LIMIT 1), '') AS first_code,
       (SELECT count(*) FROM (SELECT 1 FROM promotion_vouchers v WHERE v.promotion_id = p.id LIMIT @codes) x) AS voucher_count
FROM promotions p WHERE `+strings.Join(where, " AND ")+`
ORDER BY p.created_at DESC, p.id DESC LIMIT @limit OFFSET @offset`, args).Scan(&rows).Error
	if err != nil {
		return nil, false, err
	}
	more := len(rows) > f.Limit
	if more {
		rows = rows[:f.Limit]
	}
	out := make([]entity.Promotion, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
		out[i].Code, out[i].VoucherCount = rows[i].FirstCode, rows[i].VoucherCount
	}
	return out, more, nil
}

func (r *Repository) Find(ctx context.Context, tx *gorm.DB, id string) (*entity.Promotion, error) {
	return r.take(r.conn(ctx, tx), id)
}

func (r *Repository) Lock(ctx context.Context, tx *gorm.DB, id string) (*entity.Promotion, error) {
	// NO KEY UPDATE: orders that only point at the promotion do not wait.
	return r.take(tx.WithContext(ctx).Clauses(clause.Locking{Strength: "NO KEY UPDATE"}), id)
}

func (r *Repository) take(q *gorm.DB, id string) (*entity.Promotion, error) {
	var m model.Promotion
	if err := q.Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	out := []entity.Promotion{m.ToEntity()}
	if err := loadTargets(q.Session(&gorm.Session{NewDB: true}), out); err != nil {
		return nil, err
	}
	return &out[0], nil
}

// loadTargets fills the categories, products and customers of ps.
func loadTargets(db *gorm.DB, ps []entity.Promotion) error {
	if len(ps) == 0 {
		return nil
	}
	ids := make([]string, len(ps))
	at := make(map[string]*entity.Promotion, len(ps))
	for i := range ps {
		ids[i], at[ps[i].ID] = ps[i].ID, &ps[i]
	}
	var rows []struct{ PromotionID, Kind, TargetID string }
	if err := db.Raw(`
SELECT promotion_id, 'category' AS kind, category_id AS target_id FROM promotion_categories WHERE promotion_id IN @ids
UNION ALL
SELECT promotion_id, CASE WHEN is_excluded THEN 'excluded' ELSE 'product' END, product_id FROM promotion_products WHERE promotion_id IN @ids
UNION ALL
SELECT promotion_id, 'customer', customer_id FROM promotion_customers WHERE promotion_id IN @ids
ORDER BY 3`, map[string]any{"ids": ids}).Scan(&rows).Error; err != nil {
		return err
	}
	for _, t := range rows {
		p := at[t.PromotionID]
		switch t.Kind {
		case "category":
			p.CategoryIDs = append(p.CategoryIDs, t.TargetID)
		case "product":
			p.ProductIDs = append(p.ProductIDs, t.TargetID)
		case "excluded":
			p.ExcludedIDs = append(p.ExcludedIDs, t.TargetID)
		case "customer":
			p.CustomerIDs = append(p.CustomerIDs, t.TargetID)
		}
	}
	return nil
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, p *entity.Promotion) error {
	p.ID = utils.NewID()
	db := tx.WithContext(ctx)
	if err := db.Create(model.ToPromotionModel(p)).Error; err != nil {
		return err
	}
	return saveTargets(db, p)
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, p *entity.Promotion) error {
	db := tx.WithContext(ctx)
	p.UpdatedAt = clock.Now()
	err := db.Model(&model.Promotion{ID: p.ID}).Select("*").
		Omit("id", "status", "used", "discount_total", "created_at").Updates(model.ToPromotionModel(p)).Error
	if err != nil {
		return err
	}
	for _, table := range []string{"promotion_categories", "promotion_products", "promotion_customers"} {
		if err := db.Exec("DELETE FROM "+table+" WHERE promotion_id = ?", p.ID).Error; err != nil {
			return err
		}
	}
	return saveTargets(db, p)
}

func saveTargets(db *gorm.DB, p *entity.Promotion) error {
	for _, t := range []struct {
		sql string
		ids []string
	}{
		{"INSERT INTO promotion_categories (promotion_id, category_id) SELECT CAST(? AS uuid), id FROM categories WHERE id IN ?", p.CategoryIDs},
		{"INSERT INTO promotion_products (promotion_id, product_id) SELECT CAST(? AS uuid), id FROM products WHERE id IN ?", p.ProductIDs},
		{"INSERT INTO promotion_products (promotion_id, product_id, is_excluded) SELECT CAST(? AS uuid), id, true FROM products WHERE id IN ?", p.ExcludedIDs},
		{"INSERT INTO promotion_customers (promotion_id, customer_id) SELECT CAST(? AS uuid), id FROM customers WHERE id IN ?", p.CustomerIDs},
	} {
		if len(t.ids) == 0 {
			continue
		}
		if err := db.Exec(t.sql, p.ID, t.ids).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) SetStatus(ctx context.Context, tx *gorm.DB, id string, s entity.PromotionStatus) error {
	return tx.WithContext(ctx).Exec("UPDATE promotions SET status = ?, updated_at = now() WHERE id = ?", string(s), id).Error
}

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Exec("DELETE FROM promotions WHERE id = ?", id).Error
}

func (r *Repository) Names(ctx context.Context, p *entity.Promotion) (map[string]string, error) {
	out := map[string]string{}
	for table, ids := range map[string][]string{
		"categories": p.CategoryIDs, "products": append(append([]string{}, p.ProductIDs...), p.ExcludedIDs...), "customers": p.CustomerIDs,
	} {
		if len(ids) == 0 {
			continue
		}
		var rows []struct{ ID, Name string }
		if err := r.db.WithContext(ctx).Table(table).Select("id, name").Where("id IN ?", ids).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = row.Name
		}
	}
	return out, nil
}

func (r *Repository) HasVouchers(ctx context.Context, tx *gorm.DB, promotionID string) (bool, error) {
	var found bool
	err := r.conn(ctx, tx).Raw("SELECT EXISTS (SELECT 1 FROM promotion_vouchers WHERE promotion_id = ?)", promotionID).Scan(&found).Error
	return found, err
}

func (r *Repository) HasOrders(ctx context.Context, tx *gorm.DB, id string) (bool, error) {
	var found bool
	err := r.conn(ctx, tx).Raw("SELECT EXISTS (SELECT 1 FROM order_promotions WHERE promotion_id = ?)", id).Scan(&found).Error
	return found, err
}

func (r *Repository) Orders(ctx context.Context, id string, page, limit int) ([]entity.PromotionUse, bool, error) {
	var rows []struct {
		model.OrderPromotion
		OrderNo     string
		OrderStatus string
		Customer    string
		OrderTotal  string
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT op.*, o.order_no, o.status AS order_status, o.contact_name AS customer, o.total AS order_total
FROM order_promotions op JOIN orders o ON o.id = op.order_id
WHERE op.promotion_id = ? ORDER BY op.created_at DESC, op.id DESC LIMIT ? OFFSET ?`,
		id, limit+1, (page-1)*limit).Scan(&rows).Error
	if err != nil {
		return nil, false, err
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	out := make([]entity.PromotionUse, len(rows))
	for i := range rows {
		m := &rows[i]
		out[i] = entity.PromotionUse{OrderPromotion: m.ToEntity(), OrderNo: m.OrderNo,
			OrderStatus: entity.OrderStatus(m.OrderStatus), Customer: m.Customer, CreatedAt: m.CreatedAt}
		if err := out[i].OrderTotal.Scan(m.OrderTotal); err != nil {
			return nil, false, err
		}
	}
	return out, more, nil
}

func (r *Repository) Vouchers(ctx context.Context, promotionID, query string, page, limit int) ([]entity.PromotionCode, bool, error) {
	q := r.db.WithContext(ctx).Where("promotion_id = ?", promotionID)
	if query != "" {
		q = q.Where("code LIKE ?", strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToUpper(query))+"%")
	}
	var rows []model.PromotionVoucher
	if err := q.Order("created_at, id").Limit(limit + 1).Offset((page - 1) * limit).Find(&rows).Error; err != nil {
		return nil, false, err
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	out := make([]entity.PromotionCode, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
	}
	return out, more, nil
}

func (r *Repository) FindVoucher(ctx context.Context, tx *gorm.DB, promotionID, id string) (*entity.PromotionCode, error) {
	var m model.PromotionVoucher
	if err := r.conn(ctx, tx).Where("promotion_id = ? AND id = ?", promotionID, id).Take(&m).Error; err != nil {
		return nil, err
	}
	v := m.ToEntity()
	return &v, nil
}

func (r *Repository) AddVouchers(ctx context.Context, tx *gorm.DB, promotionID string, codes []string, usageLimit *int) (int, error) {
	rows := make([]model.PromotionVoucher, len(codes))
	for i, c := range codes {
		rows[i] = model.PromotionVoucher{ID: utils.NewID(), PromotionID: promotionID, Code: c, UsageLimit: usageLimit, IsActive: true}
	}
	res := r.conn(ctx, tx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "code"}}, DoNothing: true}).
		CreateInBatches(rows, 500)
	return int(res.RowsAffected), res.Error
}

func (r *Repository) UpdateVoucher(ctx context.Context, v *entity.PromotionCode) error {
	return r.db.WithContext(ctx).Model(&model.PromotionVoucher{}).Where("id = ?", v.ID).
		Updates(map[string]any{"usage_limit": v.UsageLimit, "is_active": v.IsActive}).Error
}

func (r *Repository) DeleteVoucher(ctx context.Context, id string) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`
DELETE FROM promotion_vouchers v WHERE v.id = ? AND NOT EXISTS (SELECT 1 FROM order_promotions WHERE voucher_id = v.id)`, id)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) SaveForCustomer(ctx context.Context, customerID, voucherID string) error {
	return r.db.WithContext(ctx).Exec(`
INSERT INTO customer_vouchers (customer_id, voucher_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, customerID, voucherID).Error
}
