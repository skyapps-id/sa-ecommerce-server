package promotion

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

// live: running at @now.
const live = `p.status = 'active' AND p.starts_at <= @now AND (p.ends_at IS NULL OR p.ends_at > @now)`

func (r *Repository) LiveAutos(ctx context.Context, tx *gorm.DB, now time.Time) ([]entity.Promotion, error) {
	db := r.conn(ctx, tx)
	var rows []model.Promotion
	if err := db.Raw(`SELECT p.* FROM promotions p WHERE p.kind = 'auto' AND `+live+`
ORDER BY p.priority DESC, p.created_at, p.id LIMIT @limit`,
		map[string]any{"now": now, "limit": maxAutos}).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.Promotion, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
	}
	return out, loadTargets(db, out)
}

func (r *Repository) ByCodes(ctx context.Context, tx *gorm.DB, codes []string) ([]entity.PromotionVoucherInput, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	db := r.conn(ctx, tx)
	var vs []model.PromotionVoucher
	if err := db.Where("code IN ?", codes).Find(&vs).Error; err != nil {
		return nil, err
	}
	return withPromotions(db, vs)
}

func (r *Repository) Offers(ctx context.Context, customerID string, now time.Time) ([]entity.PromotionVoucherInput, error) {
	db := r.db.WithContext(ctx)
	args := map[string]any{"now": now, "customer": customerID, "limit": maxOffers}
	// One code per promotion: the one the shopper saved, else the first still usable.
	given, order := "false", "v.created_at, v.id"
	if customerID != "" {
		given = `(p.audience = 'customers' AND EXISTS (
        SELECT 1 FROM promotion_customers c WHERE c.promotion_id = p.id AND c.customer_id = CAST(@customer AS uuid)))
    OR EXISTS (SELECT 1 FROM customer_vouchers s JOIN promotion_vouchers sv ON sv.id = s.voucher_id
        WHERE s.customer_id = CAST(@customer AS uuid) AND sv.promotion_id = p.id)`
		order = `EXISTS (SELECT 1 FROM customer_vouchers s WHERE s.customer_id = CAST(@customer AS uuid) AND s.voucher_id = v.id) DESC, ` + order
	}
	var vs []model.PromotionVoucher
	if err := db.Raw(`
SELECT v.* FROM promotions p
CROSS JOIN LATERAL (
    SELECT * FROM promotion_vouchers v
    WHERE v.promotion_id = p.id AND v.is_active AND (v.usage_limit IS NULL OR v.used < v.usage_limit)
    ORDER BY `+order+` LIMIT 1
) v
WHERE p.kind = 'voucher' AND `+live+` AND (p.usage_limit IS NULL OR p.used < p.usage_limit)
  AND ((p.is_listed AND p.audience <> 'customers') OR `+given+`)
ORDER BY p.priority DESC, p.ends_at NULLS LAST, p.id LIMIT @limit`, args).Scan(&vs).Error; err != nil {
		return nil, err
	}
	return withPromotions(db, vs)
}

// withPromotions loads the promotion of each code, in the codes' order.
func withPromotions(db *gorm.DB, vs []model.PromotionVoucher) ([]entity.PromotionVoucherInput, error) {
	if len(vs) == 0 {
		return nil, nil
	}
	ids := make([]string, len(vs))
	for i := range vs {
		ids[i] = vs[i].PromotionID
	}
	var ms []model.Promotion
	if err := db.Where("id IN ?", ids).Find(&ms).Error; err != nil {
		return nil, err
	}
	ps := make([]entity.Promotion, len(ms))
	for i := range ms {
		ps[i] = ms[i].ToEntity()
	}
	if err := loadTargets(db, ps); err != nil {
		return nil, err
	}
	at := make(map[string]*entity.Promotion, len(ps))
	for i := range ps {
		at[ps[i].ID] = &ps[i]
	}
	out := make([]entity.PromotionVoucherInput, len(vs))
	for i := range vs {
		c := vs[i].ToEntity()
		out[i] = entity.PromotionVoucherInput{Code: c.Code, Voucher: &c, Promotion: at[c.PromotionID]}
	}
	return out, nil
}

func (r *Repository) CategoryPaths(ctx context.Context, tx *gorm.DB, productIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(productIDs))
	if len(productIDs) == 0 {
		return out, nil
	}
	var rows []struct{ ProductID, CategoryID string }
	err := r.conn(ctx, tx).Raw(`
WITH RECURSIVE up AS (
    SELECT p.id AS product_id, c.id AS category_id, c.parent_id FROM products p JOIN categories c ON c.id = p.category_id WHERE p.id IN ?
    UNION
    SELECT up.product_id, c.id, c.parent_id FROM up JOIN categories c ON c.id = up.parent_id
)
SELECT product_id, category_id FROM up`, productIDs).Scan(&rows).Error
	for _, row := range rows {
		out[row.ProductID] = append(out[row.ProductID], row.CategoryID)
	}
	return out, err
}

func (r *Repository) IsNewCustomer(ctx context.Context, tx *gorm.DB, customerID string) (bool, error) {
	var isNew bool
	err := r.conn(ctx, tx).Raw(`
SELECT NOT EXISTS (SELECT 1 FROM orders WHERE customer_id = ? AND status NOT IN (?, ?))`,
		customerID, string(entity.OrderExpired), string(entity.OrderCancelled)).Scan(&isNew).Error
	return isNew, err
}

func (r *Repository) CustomerUsage(ctx context.Context, tx *gorm.DB, customerID string, promotionIDs []string) (map[string]int, error) {
	out := map[string]int{}
	if len(promotionIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		PromotionID string
		Used        int
	}
	err := r.conn(ctx, tx).Raw(`SELECT promotion_id, used FROM promotion_customer_usage WHERE customer_id = ? AND promotion_id IN ?`,
		customerID, promotionIDs).Scan(&rows).Error
	for _, row := range rows {
		out[row.PromotionID] = row.Used
	}
	return out, err
}

func (r *Repository) Claim(ctx context.Context, tx *gorm.DB, customerID *string, p entity.OrderPromotion, now time.Time) (bool, error) {
	db := tx.WithContext(ctx)
	res := db.Exec(`
UPDATE promotions p SET used = p.used + 1, discount_total = p.discount_total + @total
WHERE p.id = @id AND `+live+` AND (p.usage_limit IS NULL OR p.used < p.usage_limit)`,
		map[string]any{"id": p.PromotionID, "now": now, "total": p.Discount.Add(p.ShippingDiscount)})
	if res.Error != nil || res.RowsAffected == 0 {
		return false, res.Error
	}
	if p.VoucherID != nil {
		res = db.Exec(`
UPDATE promotion_vouchers SET used = used + 1
WHERE id = ? AND is_active AND (usage_limit IS NULL OR used < usage_limit)`, *p.VoucherID)
		if res.Error != nil || res.RowsAffected == 0 {
			return false, res.Error
		}
	}
	if customerID != nil {
		res = db.Exec(`
INSERT INTO promotion_customer_usage (promotion_id, customer_id, used) VALUES (@id, @customer, 1)
ON CONFLICT (promotion_id, customer_id) DO UPDATE SET used = promotion_customer_usage.used + 1
WHERE promotion_customer_usage.used < COALESCE((SELECT per_customer_limit FROM promotions WHERE id = @id), 2147483647)`,
			map[string]any{"id": p.PromotionID, "customer": *customerID})
		if res.Error != nil || res.RowsAffected == 0 {
			return false, res.Error
		}
	}
	return true, nil
}

func (r *Repository) SaveUses(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	db := tx.WithContext(ctx)
	for i := range o.Promotions {
		p := &o.Promotions[i]

		p.ID, p.OrderID = utils.NewID(), o.ID
		if err := db.Create(&model.OrderPromotion{ID: p.ID, OrderID: o.ID, PromotionID: p.PromotionID, VoucherID: p.VoucherID,
			Name: p.Name, Code: p.Code, Discount: p.Discount, ShippingDiscount: p.ShippingDiscount}).Error; err != nil {
			return err
		}
		for _, it := range o.Items {
			if a := p.Items[it.VariantID]; a.IsPositive() {
				if err := db.Exec(`INSERT INTO order_item_discounts (order_item_id, order_promotion_id, amount) VALUES (?, ?, ?)`,
					it.ID, p.ID, a).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *Repository) Release(ctx context.Context, tx *gorm.DB, o *entity.Order, now time.Time) error {
	return move(tx.WithContext(ctx), o, `
UPDATE order_promotions op SET released_at = ? WHERE order_id = ? AND released_at IS NULL
RETURNING promotion_id, voucher_id, discount + shipping_discount AS total, `+shared, -1, now, o.ID)
}

func (r *Repository) Reclaim(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	return move(tx.WithContext(ctx), o, `
UPDATE order_promotions op SET released_at = NULL WHERE order_id = ? AND released_at IS NOT NULL
RETURNING promotion_id, voucher_id, discount + shipping_discount AS total, `+shared, 1, o.ID)
}

// shared: another order of the checkout still holds the same use.
const shared = `EXISTS (
    SELECT 1 FROM order_promotions x JOIN orders xo ON xo.id = x.order_id
    WHERE x.promotion_id = op.promotion_id AND x.order_id <> op.order_id AND x.released_at IS NULL
      AND xo.checkout_id = (SELECT checkout_id FROM orders WHERE id = op.order_id)) AS shared`

// claimed is a promotion an order holds or held.
type claimed struct {
	PromotionID string
	VoucherID   *string
	Total       decimal.Decimal
	Shared      bool
}

// move adds by to the counters of the promotions mark returns, in the order
// Claim takes them. A use shared with another order is not counted again.
func move(db *gorm.DB, o *entity.Order, mark string, by int, args ...any) error {
	var rows []claimed
	if err := db.Raw(mark, args...).Scan(&rows).Error; err != nil {
		return err
	}
	slices.SortFunc(rows, func(a, b claimed) int { return cmp.Compare(a.PromotionID, b.PromotionID) })
	for _, row := range rows {
		uses := by
		if row.Shared {
			uses = 0
		}
		if err := db.Exec(`UPDATE promotions SET used = GREATEST(used + ?, 0), discount_total = discount_total + ? WHERE id = ?`,
			uses, row.Total.Mul(decimal.NewFromInt(int64(by))), row.PromotionID).Error; err != nil {
			return err
		}
		if row.Shared {
			continue
		}
		if row.VoucherID != nil {
			if err := db.Exec(`UPDATE promotion_vouchers SET used = GREATEST(used + ?, 0) WHERE id = ?`, by, *row.VoucherID).Error; err != nil {
				return err
			}
		}
		if o.CustomerID != nil {
			if err := db.Exec(`UPDATE promotion_customer_usage SET used = GREATEST(used + ?, 0) WHERE promotion_id = ? AND customer_id = ?`,
				by, row.PromotionID, *o.CustomerID).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
