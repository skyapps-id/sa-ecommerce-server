package product

import (
	"context"
	"strings"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

// Prices and availability count active variants only; variant_count counts all.
const listSelect = `
SELECT p.id, p.name, p.slug, p.translations, p.status, p.created_at, p.updated_at,
       c.id AS category_id, c.name AS category_name, c.slug AS category_slug,
       c.is_active AS category_is_active, c.translations AS category_translations,
       COALESCE(agg.price_min, 0) AS price_min,
       COALESCE(agg.price_max, 0) AS price_max,
       cheapest.compare_at_price,
       COALESCE(agg.available, 0) AS available,
       agg.variant_count,
       img.url AS image_url
FROM products p
JOIN categories c ON c.id = p.category_id
JOIN LATERAL (
    SELECT MIN(price) FILTER (WHERE is_active) AS price_min,
           MAX(price) FILTER (WHERE is_active) AS price_max,
           SUM(stock_on_hand - stock_reserved) FILTER (WHERE is_active) AS available,
           COUNT(*) AS variant_count
    FROM product_variants WHERE product_id = p.id
) agg ON true
LEFT JOIN LATERAL (
    SELECT compare_at_price FROM product_variants
    WHERE product_id = p.id AND is_active
    ORDER BY price, sort_order LIMIT 1
) cheapest ON true
LEFT JOIN LATERAL (
    SELECT url FROM product_images
    WHERE product_id = p.id
    ORDER BY sort_order LIMIT 1
) img ON true`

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
		where = append(where, "p.status = 'active'", "c.is_active", "agg.price_min IS NOT NULL")
	}
	if f.Status != nil {
		where = append(where, "p.status = ?")
		args = append(args, string(*f.Status))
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
		where = append(where, "cheapest.compare_at_price > agg.price_min")
	}

	query := listSelect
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
		query += "\nORDER BY (cheapest.compare_at_price - agg.price_min) / NULLIF(cheapest.compare_at_price, 0) DESC NULLS LAST, p.created_at DESC, p.id DESC"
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
