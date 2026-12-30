package product

import (
	"context"
	"fmt"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

const (
	// relatedNearby products are read on each side of the opened one, per category.
	relatedNearby = 12
	// relatedCandidates caps what is priced and compared.
	relatedCandidates = 100
)

// relatedQuery picks products to compare with one product: those added just
// before and just after it in its own category, in the other categories under
// the same top one, and in the whole store. Reading neighbours instead of the
// whole category keeps the cost flat however many products there are, and gives
// each product its own list.
const relatedQuery = `
WITH RECURSIVE cur AS (
    SELECT id, category_id, created_at FROM products WHERE id = @id
), up AS (
    SELECT c.id, c.parent_id FROM categories c JOIN cur ON cur.category_id = c.id
    UNION ALL
    SELECT c.id, c.parent_id FROM categories c JOIN up ON up.parent_id = c.id
), tree AS (
    SELECT id FROM up WHERE parent_id IS NULL
    UNION ALL
    SELECT c.id FROM categories c JOIN tree t ON c.parent_id = t.id
), near AS (
    SELECT n.id, CASE WHEN t.id = cur.category_id THEN 0 ELSE 1 END AS distance
    FROM cur
    CROSS JOIN tree t
    CROSS JOIN LATERAL (
        (SELECT p.id FROM products p
         WHERE p.category_id = t.id AND p.status = 'active' AND (p.created_at, p.id) < (cur.created_at, cur.id)
         ORDER BY p.created_at DESC, p.id DESC LIMIT @nearby)
        UNION ALL
        (SELECT p.id FROM products p
         WHERE p.category_id = t.id AND p.status = 'active' AND (p.created_at, p.id) > (cur.created_at, cur.id)
         ORDER BY p.created_at, p.id LIMIT @nearby)
    ) n
    UNION ALL
    SELECT n.id, 2
    FROM cur
    CROSS JOIN LATERAL (
        (SELECT p.id FROM products p
         WHERE p.status = 'active' AND p.created_at <= cur.created_at AND p.id <> cur.id
         ORDER BY p.created_at DESC LIMIT @nearby)
        UNION ALL
        (SELECT p.id FROM products p
         WHERE p.status = 'active' AND p.created_at > cur.created_at
         ORDER BY p.created_at LIMIT @nearby)
    ) n
)
SELECT id, MIN(distance) AS distance FROM near GROUP BY id ORDER BY distance, id LIMIT @max`

// FindRelated returns candidates in no particular order.
func (r *Repository) FindRelated(ctx context.Context, id string) ([]entity.RelatedProduct, error) {
	var near []struct {
		ID       string
		Distance int
	}
	db := r.db.WithContext(ctx)
	if err := db.Raw(relatedQuery, map[string]any{"id": id, "nearby": relatedNearby, "max": relatedCandidates}).Scan(&near).Error; err != nil {
		return nil, err
	}
	if len(near) == 0 {
		return nil, nil
	}
	ids := make([]string, len(near))
	distance := make(map[string]int, len(near))
	for i, n := range near {
		ids[i] = n.ID
		distance[n.ID] = n.Distance
	}
	var rows []model.ProductSummaryRow
	if err := db.Raw(fmt.Sprintf(listSelect, "true")+"\nWHERE p.id IN ? AND "+publicOnly, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.RelatedProduct, len(rows))
	for i := range rows {
		s := rows[i].ToEntity()
		out[i] = entity.RelatedProduct{ProductSummary: s, Distance: distance[s.ID]}
	}
	return out, nil
}
