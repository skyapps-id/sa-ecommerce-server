// Package marketplace stores the shops on a marketplace, what they list and
// what they sell (RFC 0031).
package marketplace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.MarketplaceRepository = (*Repository)(nil)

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

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// --- Shops ------------------------------------------------------------------------

func shops(db *gorm.DB) *gorm.DB {
	return db.Table("marketplace_shops s").Select(`s.*, w.name AS warehouse, c.name AS cash_account, c.balance, COALESCE(k.name, '') AS bank_account,
		(SELECT count(*) FROM marketplace_listings l WHERE l.shop_id = s.id AND l.status <> 'deleted') AS listings,
		(SELECT count(*) FROM marketplace_listings l WHERE l.shop_id = s.id AND l.status <> 'deleted'
		    AND l.variant_id IS NULL AND l.match = 'auto') AS unmapped,
		(SELECT count(*) FROM marketplace_jobs j WHERE j.shop_id = s.id AND j.attempts > 2) AS failing,
		COALESCE((SELECT j.error FROM marketplace_jobs j WHERE j.shop_id = s.id AND j.attempts > 2 LIMIT 1), '') AS failing_error`).
		Joins("JOIN warehouses w ON w.id = s.warehouse_id").
		Joins("JOIN cash_accounts c ON c.id = s.cash_account_id").
		Joins("LEFT JOIN cash_accounts k ON k.id = s.bank_account_id")
}

func (r *Repository) Shops(ctx context.Context) ([]entity.MarketplaceShop, error) {
	out := []entity.MarketplaceShop{}
	return out, branch.Where(ctx, shops(r.db.WithContext(ctx)), "s.branch_id").Order("s.created_at, s.id").Scan(&out).Error
}

func (r *Repository) Shop(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.MarketplaceShop, error) {
	db := r.conn(ctx, tx)
	if lock {
		if err := db.Exec("SELECT 1 FROM marketplace_shops WHERE id = ? FOR UPDATE", id).Error; err != nil {
			return nil, err
		}
	}
	var out entity.MarketplaceShop
	return &out, branch.Owned(ctx, shops(db), "s.branch_id").Where("s.id = ?", id).Take(&out).Error
}

func (r *Repository) SaveShop(ctx context.Context, tx *gorm.DB, s *entity.MarketplaceShop) error {
	now := clock.Now()
	return tx.WithContext(ctx).Raw(`
INSERT INTO marketplace_shops (id, platform, mode, external_id, name, status, access_token, refresh_token, access_expires_at,
                               warehouse_id, cash_account_id, connected_at, created_at, updated_at)
VALUES (@id, @platform, @mode, @external, @name, 'connected', @access, @refresh, @expires, @warehouse, @cash, @now, @now, @now)
ON CONFLICT (platform, mode, external_id) DO UPDATE SET
    name = CASE WHEN EXCLUDED.name = '' THEN marketplace_shops.name ELSE EXCLUDED.name END, status = 'connected',
    access_token = EXCLUDED.access_token, refresh_token = EXCLUDED.refresh_token, access_expires_at = EXCLUDED.access_expires_at,
    last_error = '', last_error_at = NULL, orders_checked_at = NULL, wallet_checked_at = NULL, wallet_error = '', products_wanted = true, updated_at = EXCLUDED.updated_at
RETURNING id`, map[string]any{"id": utils.NewID(), "platform": s.Platform, "mode": s.Mode, "external": s.ExternalID, "name": s.Name,
		"access": s.AccessToken, "refresh": s.RefreshToken, "expires": s.AccessExpiresAt, "warehouse": s.WarehouseID,
		"cash": s.CashAccountID, "now": now}).Row().Scan(&s.ID)
}

func (r *Repository) UpdateShop(ctx context.Context, tx *gorm.DB, id string, fields map[string]any) error {
	fields["updated_at"] = clock.Now()
	return r.conn(ctx, tx).Table("marketplace_shops").Where("id = ?", id).Updates(fields).Error
}

func (r *Repository) ConnectedIDs(ctx context.Context, mode string) (map[string]string, error) {
	var rows []struct{ ExternalID, ID string }
	if err := r.db.WithContext(ctx).Raw("SELECT external_id, id FROM marketplace_shops WHERE mode = ? AND status = 'connected'", mode).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, s := range rows {
		out[s.ExternalID] = s.ID
	}
	return out, nil
}

// quiet keeps a shop that just failed from being asked again at once.
const quiet = `(last_error_at IS NULL OR last_error_at < CAST(@now AS timestamptz) - interval '5 minutes')`

func (r *Repository) WantOrders(ctx context.Context, mode string, before, now time.Time) ([]entity.MarketplaceShop, error) {
	return r.take(ctx, "orders_checked_at = @now", "(orders_checked_at IS NULL OR orders_checked_at < @before)", mode, before, now)
}

func (r *Repository) WantProducts(ctx context.Context, mode string, before, now time.Time) ([]entity.MarketplaceShop, error) {
	return r.take(ctx, "products_wanted = false, products_synced_at = @now",
		"(products_wanted OR products_synced_at IS NULL OR products_synced_at < @before)", mode, before, now)
}

func (r *Repository) WantWallets(ctx context.Context, mode string, before, now time.Time) ([]entity.MarketplaceShop, error) {
	return r.take(ctx, "wallet_checked_at = @now", "(wallet_checked_at IS NULL OR wallet_checked_at < @before)", mode, before, now)
}

func (r *Repository) take(ctx context.Context, set, due, mode string, before, now time.Time) ([]entity.MarketplaceShop, error) {
	var out []entity.MarketplaceShop
	return out, r.db.WithContext(ctx).Raw(`
WITH due AS (SELECT id, orders_synced_at FROM marketplace_shops WHERE status = 'connected' AND mode = @mode AND `+due+` AND `+quiet+`
             FOR UPDATE SKIP LOCKED)
UPDATE marketplace_shops s SET `+set+` FROM due WHERE s.id = due.id RETURNING s.*`,
		map[string]any{"mode": mode, "before": before, "now": now}).Scan(&out).Error
}

// --- Listings ----------------------------------------------------------------------

// bySKU sets the variant of the listings nobody mapped by hand.
const bySKU = `
UPDATE marketplace_listings l SET variant_id = (SELECT v.id FROM product_variants v WHERE upper(v.sku) = upper(l.sku) AND l.sku <> '' LIMIT 1)
WHERE l.match = 'auto' AND `

func (r *Repository) SaveListings(ctx context.Context, tx *gorm.DB, shopID string, at time.Time, list []entity.MarketplaceListing) error {
	db := tx.WithContext(ctx)
	now := clock.Now()
	if err := db.Exec("UPDATE marketplace_listings SET status = 'deleted', updated_at = ? WHERE shop_id = ? AND created_at < ?", now, shopID, at).Error; err != nil {
		return err
	}
	rows := make([]map[string]any, len(list))
	for i, l := range list {
		rows[i] = map[string]any{"id": utils.NewID(), "shop_id": shopID, "item_id": l.ItemID, "model_id": l.ModelID, "name": l.Name,
			"variation": l.Variation, "sku": l.SKU, "image_url": l.ImageURL, "status": l.Status, "price": l.Price, "stock": l.Stock,
			"created_at": now, "updated_at": now}
	}
	for len(rows) > 0 {
		n := min(500, len(rows))
		if err := db.Table("marketplace_listings").Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "shop_id"}, {Name: "item_id"}, {Name: "model_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"name", "variation", "sku", "image_url", "status", "price", "stock", "updated_at"}),
		}).Create(rows[:n]).Error; err != nil {
			return err
		}
		rows = rows[n:]
	}
	return db.Exec(bySKU+"l.shop_id = ?", shopID).Error
}

func (r *Repository) AddListings(ctx context.Context, tx *gorm.DB, shopID string, list []entity.MarketplaceListing) error {
	now := clock.Now()
	rows := make([]map[string]any, len(list))
	for i, l := range list {
		rows[i] = map[string]any{"id": utils.NewID(), "shop_id": shopID, "item_id": l.ItemID, "model_id": l.ModelID, "name": l.Name,
			"variation": l.Variation, "sku": l.SKU, "image_url": l.ImageURL, "status": l.Status, "price": l.Price, "stock": l.Stock,
			"variant_id": l.VariantID, "match": "manual", "created_at": now, "updated_at": now}
	}
	return tx.WithContext(ctx).Table("marketplace_listings").Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "shop_id"}, {Name: "item_id"}, {Name: "model_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "variation", "sku", "image_url", "status", "price", "stock", "variant_id",
			"match", "updated_at"}),
	}).Create(rows).Error
}

func (r *Repository) ItemListings(ctx context.Context, shopID, itemID string) ([]entity.MarketplaceListing, error) {
	if err := r.db.WithContext(ctx).Exec(bySKU+"l.shop_id = ? AND l.item_id = ? AND l.variant_id IS NULL", shopID, itemID).Error; err != nil {
		return nil, err
	}
	var out []entity.MarketplaceListing
	return out, r.listings(ctx).Where("l.shop_id = ? AND l.item_id = ? AND l.status <> 'deleted'", shopID, itemID).Order("l.id").Scan(&out).Error
}

func (r *Repository) Listed(ctx context.Context, shopID, productID string) (bool, error) {
	var yes bool
	return yes, r.db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM marketplace_listings l JOIN product_variants v ON v.id = l.variant_id
		WHERE l.shop_id = ? AND v.product_id = ? AND l.status <> 'deleted')`, shopID, productID).Row().Scan(&yes)
}

func (r *Repository) ShopStock(ctx context.Context, shopID, productID string) (map[string]int, error) {
	var rows []struct {
		VariantID string
		Available int
	}
	if err := r.db.WithContext(ctx).Raw("SELECT l.variant_id, "+available+` AS available
		FROM (SELECT id AS variant_id FROM product_variants WHERE product_id = @product) l CROSS JOIN marketplace_shops s WHERE s.id = @shop`,
		map[string]any{"product": productID, "shop": shopID, "today": clock.Today().Format(time.DateOnly)}).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, x := range rows {
		out[x.VariantID] = x.Available
	}
	return out, nil
}

func (r *Repository) PublishSettings(ctx context.Context, shopID, categoryID string) (*entity.MarketplacePublishSettings, error) {
	var raw []byte
	err := r.db.WithContext(ctx).Raw("SELECT settings FROM marketplace_publish_settings WHERE shop_id = ? AND category_id = ?", shopID, categoryID).
		Row().Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &entity.MarketplacePublishSettings{}
	return out, json.Unmarshal(raw, out)
}

func (r *Repository) SavePublishSettings(ctx context.Context, tx *gorm.DB, shopID, categoryID string, s *entity.MarketplacePublishSettings) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return tx.WithContext(ctx).Exec(`INSERT INTO marketplace_publish_settings (shop_id, category_id, settings) VALUES (?, ?, ?)
		ON CONFLICT (shop_id, category_id) DO UPDATE SET settings = excluded.settings, updated_at = now()`, shopID, categoryID, string(raw)).Error
}

func (r *Repository) EnsureListing(ctx context.Context, tx *gorm.DB, l *entity.MarketplaceListing) error {
	db := tx.WithContext(ctx)
	if err := db.Exec(`INSERT INTO marketplace_listings (id, shop_id, item_id, model_id, name, variation, sku, price)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (shop_id, item_id, model_id) DO NOTHING`,
		utils.NewID(), l.ShopID, l.ItemID, l.ModelID, l.Name, l.Variation, l.SKU, l.Price).Error; err != nil {
		return err
	}
	if err := db.Raw("SELECT id, variant_id FROM marketplace_listings WHERE shop_id = ? AND item_id = ? AND model_id = ?",
		l.ShopID, l.ItemID, l.ModelID).Row().Scan(&l.ID, &l.VariantID); err != nil || l.VariantID != nil {
		return err
	}
	if err := db.Exec(bySKU+"l.id = ?", l.ID).Error; err != nil {
		return err
	}
	return db.Raw("SELECT variant_id FROM marketplace_listings WHERE id = ?", l.ID).Row().Scan(&l.VariantID)
}

// available is what shop s may sell of listing l: no expired batch, less the buffer.
const available = `CAST(floor(GREATEST(0, COALESCE((SELECT sum(b.qty_available) FROM stock_balances b
    LEFT JOIN stock_batches sb ON sb.id = b.batch_id
    WHERE b.variant_id = l.variant_id AND b.warehouse_id = s.warehouse_id
      AND (sb.expiry_date IS NULL OR sb.expiry_date >= CAST(@today AS date))), 0) - s.stock_buffer)) AS integer)`

func (r *Repository) listings(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Table("marketplace_listings l").
		Select(`l.*, s.name AS shop, COALESCE(CAST(p.id AS text), '') AS product_id, COALESCE(v.sku, '') AS variant_sku,
			COALESCE(p.name || COALESCE(NULLIF(' (' || `+model.VariantLabelSQL+` || ')', ' ()'), ''), '') AS product,
			CASE WHEN l.variant_id IS NULL THEN 0 ELSE `+available+` END AS available,
			(SELECT count(DISTINCT ol.order_id) FROM marketplace_order_lines ol JOIN marketplace_orders o ON o.id = ol.order_id
			    WHERE ol.listing_id = l.id AND ol.variant_id IS NULL AND o.hold = 'unmapped') AS waiting`,
			map[string]any{"today": clock.Today().Format(time.DateOnly)}).
		Joins("JOIN marketplace_shops s ON s.id = l.shop_id").
		Joins("LEFT JOIN product_variants v ON v.id = l.variant_id").
		Joins("LEFT JOIN products p ON p.id = v.product_id")
}

func (r *Repository) Listings(ctx context.Context, f entity.MarketplaceListingFilter) (*entity.MarketplaceListingList, error) {
	out := &entity.MarketplaceListingList{Items: []entity.MarketplaceListing{}}
	// Those still to map: an item staff left out on purpose is done.
	count := branch.Where(ctx, r.db.WithContext(ctx).Table("marketplace_listings l").Joins("JOIN marketplace_shops s ON s.id = l.shop_id"), "s.branch_id").
		Where("l.status <> 'deleted' AND l.variant_id IS NULL AND l.match = 'auto' AND s.status <> 'disconnected'")
	q := branch.Where(ctx, r.listings(ctx), "s.branch_id").Where("l.status <> 'deleted' AND s.status <> 'disconnected'")
	if f.ShopID != "" {
		q, count = q.Where("l.shop_id = ?", f.ShopID), count.Where("l.shop_id = ?", f.ShopID)
	}
	var n int64
	if err := count.Count(&n).Error; err != nil {
		return nil, err
	}
	out.Unmapped = int(n)
	if f.Mapped != nil {
		if *f.Mapped {
			q = q.Where("l.variant_id IS NOT NULL")
		} else {
			q = q.Where("l.variant_id IS NULL")
		}
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where("(l.name ILIKE ? OR l.sku ILIKE ? OR l.variation ILIKE ? OR l.item_id = ? OR v.sku ILIKE ? OR p.name ILIKE ?)", p, p, p, f.Search, p, p)
	}
	if err := q.Order("l.name, l.item_id, l.variation, l.id").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).Scan(&out.Items).Error; err != nil {
		return nil, err
	}
	if len(out.Items) > f.Limit {
		out.Items, out.HasMore = out.Items[:f.Limit], true
	}
	return out, nil
}

func (r *Repository) Listing(ctx context.Context, id string) (*entity.MarketplaceListing, error) {
	var out entity.MarketplaceListing
	return &out, branch.Owned(ctx, r.listings(ctx), "s.branch_id").Where("l.id = ?", id).Take(&out).Error
}

func (r *Repository) ListingVariant(ctx context.Context, tx *gorm.DB, id string) (*string, error) {
	var out *string
	return out, tx.WithContext(ctx).Raw("SELECT variant_id FROM marketplace_listings WHERE id = ?", id).Row().Scan(&out)
}

func (r *Repository) SetListingVariant(ctx context.Context, tx *gorm.DB, id string, variantID *string, automatic bool) error {
	db := tx.WithContext(ctx)
	match := "manual"
	if automatic {
		match = "auto"
	}
	if err := db.Exec("UPDATE marketplace_listings SET variant_id = ?, match = ?, stock_error = '', stock_retry_at = NULL, updated_at = ? WHERE id = ?",
		variantID, match, clock.Now(), id).Error; err != nil || !automatic {
		return err
	}
	return db.Exec(bySKU+"l.id = ?", id).Error
}

func (r *Repository) VariantExists(ctx context.Context, id string) (bool, error) {
	var yes bool
	err := r.db.WithContext(ctx).Raw("SELECT EXISTS (SELECT 1 FROM product_variants WHERE id = ?)", id).Scan(&yes).Error
	return yes, err
}

func (r *Repository) StockToSend(ctx context.Context, shopID string, now time.Time, limit int) ([]repository.StockToSend, error) {
	var out []repository.StockToSend
	return out, r.db.WithContext(ctx).Raw(`
SELECT listing_id, item_id, model_id, available FROM (
    SELECT l.id AS listing_id, l.item_id, l.model_id, l.stock, `+available+` AS available
    FROM marketplace_listings l JOIN marketplace_shops s ON s.id = l.shop_id
    WHERE l.shop_id = @shop AND l.status <> 'deleted' AND l.variant_id IS NOT NULL AND (l.stock_retry_at IS NULL OR l.stock_retry_at <= @now)
      AND EXISTS (SELECT 1 FROM stock_balances b WHERE b.variant_id = l.variant_id)
) x WHERE available IS DISTINCT FROM stock ORDER BY item_id, model_id LIMIT @limit`,
		map[string]any{"shop": shopID, "now": now, "today": clock.Today().Format(time.DateOnly), "limit": limit}).Scan(&out).Error
}

func (r *Repository) SetListingStock(ctx context.Context, id string, stock *int, refusal string, retry *time.Time) error {
	return r.db.WithContext(ctx).Exec("UPDATE marketplace_listings SET stock = COALESCE(?, stock), stock_error = ?, stock_retry_at = ? WHERE id = ?",
		stock, refusal, retry, id).Error
}

func (r *Repository) FillLinks(ctx context.Context, shopID, productID string) (int, error) {
	only, args := "", []any{clock.Now(), shopID}
	if productID != "" {
		only, args = " AND p.id = ?", append(args, productID)
	}
	res := r.db.WithContext(ctx).Exec(`
UPDATE products p SET shop_links = p.shop_links || jsonb_build_object('shopee', 'https://shopee.co.id/product/' || x.external_id || '/' || x.item_id),
       updated_at = ?
FROM (SELECT DISTINCT ON (v.product_id) v.product_id, l.item_id, s.external_id
      FROM marketplace_listings l JOIN marketplace_shops s ON s.id = l.shop_id JOIN product_variants v ON v.id = l.variant_id
      WHERE l.shop_id = ? AND l.status = 'active' ORDER BY v.product_id, l.item_id) x
WHERE p.id = x.product_id AND COALESCE(p.shop_links->>'shopee', '') = ''`+only, args...)
	return int(res.RowsAffected), res.Error
}

// --- Jobs --------------------------------------------------------------------------

func (r *Repository) Enqueue(ctx context.Context, tx *gorm.DB, shopID string, numbers []string, at time.Time) error {
	rows := make([]map[string]any, 0, len(numbers))
	seen := map[string]bool{}
	for _, n := range numbers {
		if n != "" && !seen[n] {
			seen[n] = true
			rows = append(rows, map[string]any{"shop_id": shopID, "number": n, "run_at": at})
		}
	}
	for len(rows) > 0 {
		n := min(500, len(rows))
		if err := r.conn(ctx, tx).Table("marketplace_jobs").Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "shop_id"}, {Name: "number"}},
			DoUpdates: clause.Assignments(map[string]any{"version": gorm.Expr("marketplace_jobs.version + 1"),
				"run_at": gorm.Expr("LEAST(marketplace_jobs.run_at, EXCLUDED.run_at)")}),
		}).Create(rows[:n]).Error; err != nil {
			return err
		}
		rows = rows[n:]
	}
	return nil
}

func (r *Repository) EnqueueOpen(ctx context.Context, tx *gorm.DB, shopID string, at time.Time) error {
	var numbers []string
	if err := r.conn(ctx, tx).Raw(`SELECT number FROM marketplace_orders WHERE shop_id = ? AND settled_at IS NULL
		AND NOT (status = 'cancelled' AND stock_state = 'none') AND hold <> 'external'`, shopID).Scan(&numbers).Error; err != nil {
		return err
	}
	return r.Enqueue(ctx, tx, shopID, numbers, at)
}

func (r *Repository) Jobs(ctx context.Context, mode string, now, lease time.Time, limit int) ([]repository.MarketplaceJob, error) {
	var out []repository.MarketplaceJob
	return out, r.db.WithContext(ctx).Raw(`
WITH due AS (SELECT j.shop_id, j.number FROM marketplace_jobs j JOIN marketplace_shops s ON s.id = j.shop_id
             WHERE j.run_at <= @now AND s.status = 'connected' AND s.mode = @mode ORDER BY j.run_at LIMIT @limit FOR UPDATE OF j SKIP LOCKED)
UPDATE marketplace_jobs j SET run_at = @lease FROM due WHERE j.shop_id = due.shop_id AND j.number = due.number
RETURNING j.shop_id, j.number, j.version, j.attempts`,
		map[string]any{"now": now, "mode": mode, "limit": limit, "lease": lease}).Scan(&out).Error
}

func (r *Repository) JobDone(ctx context.Context, j repository.MarketplaceJob) error {
	return r.db.WithContext(ctx).Exec("DELETE FROM marketplace_jobs WHERE shop_id = ? AND number = ? AND version = ?", j.ShopID, j.Number, j.Version).Error
}

func (r *Repository) JobFailed(ctx context.Context, j repository.MarketplaceJob, reason string, retry time.Time) error {
	return r.db.WithContext(ctx).Exec("UPDATE marketplace_jobs SET attempts = attempts + 1, error = ?, run_at = ? WHERE shop_id = ? AND number = ?",
		reason, retry, j.ShopID, j.Number).Error
}

// none turns "not there" into nil.
func none[T any](v *T, err error) (*T, error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return v, err
}

// SampleProducts are what the simulator lists.
func (r *Repository) SampleProducts(ctx context.Context) ([]entity.MarketplaceSample, error) {
	var out []entity.MarketplaceSample
	return out, r.db.WithContext(ctx).Raw(`
SELECT v.id AS variant_id, p.id AS product_id, p.name, ` + model.VariantLabelSQL + ` AS variation, v.sku, round(v.price) AS price,
       COALESCE((SELECT url FROM product_images WHERE product_id = p.id ORDER BY sort_order LIMIT 1), '') AS image_url
FROM products p JOIN product_variants v ON v.product_id = p.id AND v.is_active
WHERE p.status = 'active'
ORDER BY (SELECT COALESCE(sum(b.qty_available), 0) FROM stock_balances b JOIN product_variants x ON x.id = b.variant_id WHERE x.product_id = p.id) DESC,
         p.created_at, p.id, v.sort_order, v.id LIMIT 60`).Scan(&out).Error
}
