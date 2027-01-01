// Package flashsale stores flash sale sessions and claims their quota (RFC 0009).
package flashsale

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.FlashSaleRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) conn(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *Repository) FindAll(ctx context.Context, limit int) ([]entity.FlashSale, error) {
	var rows []model.FlashSale
	if err := r.db.WithContext(ctx).Order("starts_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	return r.withItems(r.db.WithContext(ctx), rows)
}

func (r *Repository) FindByID(ctx context.Context, tx *gorm.DB, id string) (*entity.FlashSale, error) {
	db := r.conn(ctx, tx)
	var m model.FlashSale
	if err := db.Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	out, err := r.withItems(db, []model.FlashSale{m})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (r *Repository) FindCurrent(ctx context.Context, now, upTo time.Time) (*entity.FlashSale, error) {
	db := r.db.WithContext(ctx)
	var m model.FlashSale
	err := db.Where("is_active AND starts_at <= ? AND ? < ends_at", now, now).
		Order("starts_at").Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = db.Where("is_active AND starts_at > ? AND starts_at <= ?", now, upTo).
			Order("starts_at").Take(&m).Error
	}
	if err != nil {
		return nil, err
	}
	out, err := r.withItems(db, []model.FlashSale{m})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// itemSelect reads items with what the admin and the storefront show of them.
// variant_online_stock is a view, not a table (migration 2026122811).
const itemSelect = `
SELECT fi.id, fi.flash_sale_id, fi.variant_id, fi.flash_price, fi.quota, fi.sold,
       fi.per_customer_limit, fi.sort_order,
       v.product_id, v.sku, v.options, v.price, v.compare_at_price,
       COALESCE((SELECT floor(os.on_hand)::int FROM variant_online_stock os WHERE os.variant_id = v.id), 0) AS stock_on_hand,
       COALESCE((SELECT ceil(os.reserved)::int FROM variant_online_stock os WHERE os.variant_id = v.id), 0) AS stock_reserved, v.is_active AS variant_active,
       p.name AS product_name, p.slug AS product_slug, p.status AS product_status, p.shop_only,
       p.option_names, p.translations, c.is_active AS category_active,
       (SELECT i.url FROM product_images i WHERE i.product_id = p.id
        ORDER BY i.sort_order, i.id LIMIT 1) AS image_url
FROM flash_sale_items fi
JOIN product_variants v ON v.id = fi.variant_id
JOIN products p ON p.id = v.product_id
JOIN categories c ON c.id = p.category_id
WHERE fi.flash_sale_id IN ?
ORDER BY fi.sort_order, fi.id`

func (r *Repository) withItems(db *gorm.DB, sales []model.FlashSale) ([]entity.FlashSale, error) {
	out := make([]entity.FlashSale, len(sales))
	if len(sales) == 0 {
		return out, nil
	}
	ids := make([]string, len(sales))
	at := make(map[string]int, len(sales))
	for i := range sales {
		out[i] = *sales[i].ToEntity()
		out[i].Items = []entity.FlashSaleItem{}
		ids[i] = sales[i].ID
		at[sales[i].ID] = i
	}
	var rows []model.FlashSaleItemRow
	if err := db.Raw(itemSelect, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		k := at[rows[i].FlashSaleID]
		out[k].Items = append(out[k].Items, rows[i].ToEntity())
	}
	return out, nil
}

func (r *Repository) LockSchedule(ctx context.Context, tx *gorm.DB) error {
	return tx.WithContext(ctx).Exec(`SELECT pg_advisory_xact_lock(hashtext('flash_sales_schedule'))`).Error
}

func (r *Repository) Overlapping(ctx context.Context, tx *gorm.DB, s *entity.FlashSale) ([]entity.FlashSale, error) {
	q := r.conn(ctx, tx).Where("is_active AND starts_at < ? AND ? < ends_at", s.EndsAt, s.StartsAt)
	if s.ID != "" {
		q = q.Where("id <> ?", s.ID)
	}
	var rows []model.FlashSale
	if err := q.Order("starts_at").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.FlashSale, len(rows))
	for i := range rows {
		out[i] = *rows[i].ToEntity()
	}
	return out, nil
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, s *entity.FlashSale) error {
	s.ID = utils.NewID()
	db := tx.WithContext(ctx)
	if err := db.Create(&model.FlashSale{ID: s.ID, Title: s.Title, StartsAt: s.StartsAt, EndsAt: s.EndsAt,
		IsActive: s.IsActive}).Error; err != nil {
		return err
	}
	for i := range s.Items {
		if err := insertItem(db, s.ID, &s.Items[i]); err != nil {
			return err
		}
	}
	return nil
}

func insertItem(db *gorm.DB, saleID string, it *entity.FlashSaleItem) error {
	it.ID, it.FlashSaleID = utils.NewID(), saleID
	return db.Exec(`
INSERT INTO flash_sale_items (id, flash_sale_id, variant_id, flash_price, quota, per_customer_limit, sort_order)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		it.ID, saleID, it.VariantID, it.FlashPrice, it.Quota, it.PerCustomerLimit, it.SortOrder).Error
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, s *entity.FlashSale) error {
	db := tx.WithContext(ctx)
	if err := db.Model(&model.FlashSale{}).Where("id = ?", s.ID).Updates(map[string]any{
		"title": s.Title, "starts_at": s.StartsAt, "ends_at": s.EndsAt, "is_active": s.IsActive,
		"updated_at": clock.Now(),
	}).Error; err != nil {
		return err
	}
	keep := make([]string, 0, len(s.Items))
	for _, it := range s.Items {
		keep = append(keep, it.VariantID)
	}
	del := db.Where("flash_sale_id = ?", s.ID)
	if len(keep) > 0 {
		del = del.Where("variant_id NOT IN ?", keep)
	}
	if err := del.Delete(&flashSaleItem{}).Error; err != nil {
		return err
	}
	for i := range s.Items {
		it := &s.Items[i]
		if it.ID == "" {
			if err := insertItem(db, s.ID, it); err != nil {
				return err
			}
			continue
		}
		if err := db.Exec(`
UPDATE flash_sale_items
SET flash_price = ?, quota = ?, per_customer_limit = ?, sort_order = ?, updated_at = now()
WHERE id = ?`, it.FlashPrice, it.Quota, it.PerCustomerLimit, it.SortOrder, it.ID).Error; err != nil {
			return err
		}
	}
	return nil
}

// flashSaleItem names the table for deletes.
type flashSaleItem struct{}

func (flashSaleItem) TableName() string { return "flash_sale_items" }

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Where("id = ?", id).Delete(&model.FlashSale{}).Error
}

func (r *Repository) HasOrders(ctx context.Context, tx *gorm.DB, id string) (bool, error) {
	var found bool
	err := r.conn(ctx, tx).Raw(`
SELECT EXISTS (
    SELECT 1 FROM order_items oi JOIN flash_sale_items fi ON fi.id = oi.flash_sale_item_id
    WHERE fi.flash_sale_id = ?)`, id).Scan(&found).Error
	return found, err
}

// variantSelect reads variants with their product, like the cart does.
// variant_online_stock is a view, not a table (migration 2026122811).
const variantSelect = `
SELECT v.id AS variant_id, v.product_id, v.sku, v.options, v.price, v.compare_at_price,
       v.weight_gram, COALESCE((SELECT floor(os.on_hand)::int FROM variant_online_stock os WHERE os.variant_id = v.id), 0) AS stock_on_hand,
       COALESCE((SELECT ceil(os.reserved)::int FROM variant_online_stock os WHERE os.variant_id = v.id), 0) AS stock_reserved, v.is_active AS variant_active,
       p.name AS product_name, p.slug AS product_slug, p.status AS product_status, p.shop_only,
       p.option_names, p.translations, c.is_active AS category_active,
       (SELECT i.url FROM product_images i WHERE i.product_id = p.id
        ORDER BY i.sort_order, i.id LIMIT 1) AS image_url
FROM product_variants v
JOIN products p ON p.id = v.product_id
JOIN categories c ON c.id = p.category_id
`

func toVariants(rows []model.CartLine) []entity.FlashVariant {
	out := make([]entity.FlashVariant, len(rows))
	for i := range rows {
		l := rows[i].ToEntity()
		out[i] = entity.FlashVariant{Variant: l.Variant, Product: l.Product, ImageURL: l.ImageURL}
	}
	return out
}

func (r *Repository) Variants(ctx context.Context, tx *gorm.DB, ids []string) ([]entity.FlashVariant, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.CartLine
	if err := r.conn(ctx, tx).Raw(variantSelect+"WHERE v.id IN ?", ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return toVariants(rows), nil
}

func (r *Repository) SearchVariants(ctx context.Context, query string, limit int) ([]entity.FlashVariant, error) {
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query) + "%"
	var rows []model.CartLine
	if err := r.db.WithContext(ctx).Raw(variantSelect+`
WHERE p.status <> 'archived' AND (p.name ILIKE ? OR v.sku ILIKE ?)
ORDER BY p.name, v.sort_order, v.id
LIMIT ?`, like, like, limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return toVariants(rows), nil
}

func (r *Repository) Claim(ctx context.Context, tx *gorm.DB, itemID string, qty int) (bool, error) {
	res := tx.WithContext(ctx).Exec(`
UPDATE flash_sale_items fi
SET sold = fi.sold + ?, updated_at = now()
FROM flash_sales fs
WHERE fi.id = ? AND fs.id = fi.flash_sale_id
  AND fs.is_active AND fs.starts_at <= now() AND now() < fs.ends_at
  AND fi.sold + ? <= fi.quota`, qty, itemID, qty)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) Release(ctx context.Context, tx *gorm.DB, orderID string) error {
	// Locked in the order checkout claims them: by variant.
	if err := tx.WithContext(ctx).Exec(`
SELECT 1 FROM flash_sale_items
WHERE id IN (SELECT flash_sale_item_id FROM order_items WHERE order_id = ?)
ORDER BY variant_id, id FOR NO KEY UPDATE`, orderID).Error; err != nil {
		return err
	}
	return tx.WithContext(ctx).Exec(`
UPDATE flash_sale_items fi
SET sold = GREATEST(fi.sold - x.qty, 0), updated_at = now()
FROM (
    SELECT flash_sale_item_id, SUM(quantity) AS qty FROM order_items
    WHERE order_id = ? AND flash_sale_item_id IS NOT NULL
    GROUP BY flash_sale_item_id
) x
WHERE fi.id = x.flash_sale_item_id`, orderID).Error
}
