package product

import (
	"context"
	"fmt"
	"strings"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

// listSelect: prices and availability count active variants only;
// variant_count counts all. %s is "true" when a live flash price replaces the
// price (the storefront), "false" for the admin (RFC 0009 §2).
const listSelect = `
SELECT p.id, p.name, p.slug, p.translations, p.status, p.created_at, p.updated_at,
       c.id AS category_id, c.name AS category_name, c.slug AS category_slug,
       c.is_active AS category_is_active, c.translations AS category_translations,
       COALESCE(agg.price_min, 0) AS price_min,
       COALESCE(agg.price_max, 0) AS price_max,
       agg.compare_at_price,
       COALESCE(agg.available, 0) AS available,
       agg.variant_count,
       agg.flash_ends_at,
       rt.star1, rt.star2, rt.star3, rt.star4, rt.star5,
       img.url AS image_url
FROM products p
JOIN categories c ON c.id = p.category_id
JOIN LATERAL (
    SELECT MIN(e.price) FILTER (WHERE e.is_active) AS price_min,
           MAX(e.price) FILTER (WHERE e.is_active) AS price_max,
           SUM(e.stock_on_hand - e.stock_reserved) FILTER (WHERE e.is_active) AS available,
           COUNT(*) AS variant_count,
           -- the compare-at price of the cheapest active variant
           (array_agg(e.compare_at ORDER BY e.price, e.sort_order) FILTER (WHERE e.is_active))[1] AS compare_at_price,
           MIN(e.flash_ends_at) FILTER (WHERE e.is_active) AS flash_ends_at
    FROM (
        -- variant_online_stock is a view, not a table (migration 2026122811)
        SELECT v.is_active, v.sort_order,
               COALESCE(os.on_hand, 0) AS stock_on_hand, COALESCE(os.reserved, 0) AS stock_reserved,
               COALESCE(fl.flash_price, v.price) AS price,
               CASE WHEN fl.flash_price IS NULL THEN v.compare_at_price
                    ELSE GREATEST(v.price, COALESCE(v.compare_at_price, v.price)) END AS compare_at,
               fl.flash_ends_at
        FROM product_variants v
        LEFT JOIN LATERAL (
            SELECT fi.flash_price, fs.ends_at AS flash_ends_at
            FROM flash_sale_items fi
            JOIN flash_sales fs ON fs.id = fi.flash_sale_id
            WHERE %s AND fi.variant_id = v.id AND fs.is_active
              AND fs.starts_at <= now() AND now() < fs.ends_at AND fi.sold < fi.quota
            LIMIT 1
        ) fl ON true
        LEFT JOIN LATERAL (
            SELECT floor(on_hand)::int AS on_hand, ceil(reserved)::int AS reserved
            FROM variant_online_stock
            WHERE variant_id = v.id
            LIMIT 1 -- keeps the stock per variant; without it the whole view is summed up
        ) os ON true
        WHERE v.product_id = p.id
    ) e
) agg ON true
LEFT JOIN LATERAL (
    SELECT url FROM product_images
    WHERE product_id = p.id
    ORDER BY sort_order LIMIT 1
) img ON true
LEFT JOIN product_rating_totals rt ON rt.product_id = p.id`

// publicOnly keeps what the storefront may show.
const publicOnly = "p.status = 'active' AND c.is_active AND agg.price_min IS NOT NULL"

// categoryTree selects a category and every category below it.
const categoryTree = `p.category_id IN (
    WITH RECURSIVE tree AS (
        SELECT id FROM categories WHERE id = ?
        UNION ALL
        SELECT c2.id FROM categories c2 JOIN tree t ON c2.parent_id = t.id
    ) SELECT id FROM tree)`

// FindAll fetches limit+1 rows to report HasMore without a total count.
func (r *Repository) FindAll(ctx context.Context, f entity.ProductFilter) (*entity.ProductListResult, error) {
	var where []string
	var args []any
	if f.PublicOnly {
		where = append(where, publicOnly)
	}
	if len(f.Statuses) > 0 {
		where = append(where, "p.status IN ?")
		args = append(args, f.Statuses)
	}
	if f.Search != "" {
		cond, a := model.AnyName("p.", "%"+escapeLike(f.Search)+"%")
		where = append(where, cond)
		args = append(args, a...)
	}
	if f.CategoryID != "" {
		where = append(where, categoryTree)
		args = append(args, f.CategoryID)
	}
	if f.OnSale {
		where = append(where, "agg.compare_at_price > agg.price_min")
	}

	if f.Place != "" {
		// variant_branch_stock is a view, not a table (migration 2026122811).
		// The same rule as the places on the card (branch.Stocked).
		where = append(where, `EXISTS (
    SELECT 1 FROM product_variants pv
    JOIN variant_branch_stock bs ON bs.variant_id = pv.id
    JOIN branches b ON b.id = bs.branch_id
    WHERE pv.product_id = p.id AND pv.is_active AND floor(bs.on_hand) - ceil(bs.reserved) > 0
      AND COALESCE(NULLIF(b.city, ''), b.name) = ?)`)
		args = append(args, f.Place)
	}

	flash := "false"
	if f.PublicOnly {
		flash = "true"
	}
	query := fmt.Sprintf(listSelect, flash)
	if len(where) > 0 {
		query += "\nWHERE " + strings.Join(where, " AND ")
	}
	switch f.Sort {
	case entity.SortPriceAsc:
		query += "\nORDER BY price_min ASC, p.id"
	case entity.SortPriceDesc:
		query += "\nORDER BY price_min DESC, p.id"
	case entity.SortDiscount:
		// Same percentage the storefront shows: cheapest variant against its compare-at price.
		query += "\nORDER BY (agg.compare_at_price - agg.price_min) / NULLIF(agg.compare_at_price, 0) DESC NULLS LAST, p.created_at DESC, p.id DESC"
	default:
		query += "\nORDER BY p.created_at DESC, p.id DESC"
	}
	query += "\nLIMIT ? OFFSET ?"
	args = append(args, f.Limit+1, (f.Page-1)*f.Limit)

	var rows []model.ProductSummaryRow
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}

	hasMore := len(rows) > f.Limit
	if hasMore {
		rows = rows[:f.Limit]
	}
	out := &entity.ProductListResult{Items: make([]entity.ProductSummary, len(rows)), HasMore: hasMore}
	for i := range rows {
		out.Items[i] = rows[i].ToEntity()
	}
	return out, nil
}

// escapeLike makes % and _ in a search term match literally.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
