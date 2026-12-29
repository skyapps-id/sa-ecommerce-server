// Package inventory reads stock per variant and the stock ledger.
package inventory

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

var _ repository.InventoryRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// variantLabel joins option values in the product's option order: "M / Merah".
const variantLabel = `COALESCE((
    SELECT string_agg(v.options->>o.name, ' / ' ORDER BY o.ord)
    FROM jsonb_array_elements_text(p.option_names) WITH ORDINALITY AS o(name, ord)
), '')`

const stockSelect = `
WITH s AS (
    SELECT v.id AS variant_id, v.sku, v.is_active, v.sort_order,
           v.stock_on_hand, v.stock_reserved, v.stock_on_hand - v.stock_reserved AS available,
           p.id AS product_id, p.name AS product_name, p.status AS product_status,
           ` + variantLabel + ` AS variant_label,
           (SELECT url FROM product_images WHERE product_id = p.id ORDER BY sort_order LIMIT 1) AS image_url
    FROM product_variants v
    JOIN products p ON p.id = v.product_id
    %WHERE%
)`

type stockRow struct {
	VariantID     string
	SKU           string `gorm:"column:sku"`
	VariantLabel  string
	IsActive      bool
	StockOnHand   int
	StockReserved int
	ProductID     string
	ProductName   string
	ProductStatus string
	ImageURL      *string
}

type countsRow struct {
	All int
	Low int
	Out int
}

// matchVariant matches a product name (any language) or a SKU.
func matchVariant(term string) (string, []any) {
	pattern := "%" + escapeLike(term) + "%"
	cond, args := model.AnyName("p.", pattern)
	return "(" + cond + " OR v.sku ILIKE ?)", append(args, pattern)
}

func (r *Repository) Stock(ctx context.Context, f entity.StockFilter, lowAt int) (*entity.StockList, error) {
	with, args := stockSelect, []any{}
	if f.Search != "" {
		cond, a := matchVariant(f.Search)
		with = strings.Replace(with, "%WHERE%", "WHERE "+cond, 1)
		args = append(args, a...)
	} else {
		with = strings.Replace(with, "%WHERE%", "", 1)
	}

	var counts countsRow
	if err := r.db.WithContext(ctx).Raw(with+`
SELECT COUNT(*) AS all,
       COUNT(*) FILTER (WHERE available BETWEEN 1 AND ?) AS low,
       COUNT(*) FILTER (WHERE available <= 0) AS out
FROM s`, append(append([]any{}, args...), lowAt)...).Scan(&counts).Error; err != nil {
		return nil, err
	}

	query, qargs := with+"\nSELECT * FROM s", append([]any{}, args...)
	switch f.Level {
	case entity.StockLevelLow:
		query += "\nWHERE available BETWEEN 1 AND ?"
		qargs = append(qargs, lowAt)
	case entity.StockLevelOut:
		query += "\nWHERE available <= 0"
	}
	if f.Sort == entity.StockSortAvailable {
		query += "\nORDER BY available, lower(product_name), product_id, sort_order, variant_id"
	} else {
		query += "\nORDER BY lower(product_name), product_id, sort_order, variant_id"
	}
	query += "\nLIMIT ? OFFSET ?"
	qargs = append(qargs, f.Limit+1, (f.Page-1)*f.Limit)

	var rows []stockRow
	if err := r.db.WithContext(ctx).Raw(query, qargs...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.StockList{Counts: entity.StockCounts(counts), HasMore: len(rows) > f.Limit}
	if out.HasMore {
		rows = rows[:f.Limit]
	}
	out.Items = make([]entity.StockItem, len(rows))
	for i, row := range rows {
		out.Items[i] = entity.StockItem{
			VariantID: row.VariantID, SKU: row.SKU, VariantLabel: row.VariantLabel, IsActive: row.IsActive,
			StockOnHand: row.StockOnHand, StockReserved: row.StockReserved,
			ProductID: row.ProductID, ProductName: row.ProductName,
			ProductStatus: entity.ProductStatus(row.ProductStatus), ImageURL: row.ImageURL,
		}
	}
	return out, nil
}

type ledgerRow struct {
	model.StockMovement
	OnHandAfter   int
	ReservedAfter int
	SKU           string `gorm:"column:sku"`
	VariantLabel  string
	ProductID     string
	ProductName   string
}

func (r *Repository) Movements(ctx context.Context, f entity.StockMovementFilter) (*entity.StockLedger, error) {
	// The window runs over each variant's whole ledger, so the filters sit
	// outside it: filtering first would leave rows out of the running stock.
	query := `
WITH m AS (
    SELECT sm.*, v.sku, p.id AS product_id, p.name AS product_name,
           p.name, p.translations, -- for model.AnyName
           ` + variantLabel + ` AS variant_label,
           v.stock_on_hand  - COALESCE(SUM(sm.delta_on_hand)  OVER newer, 0) AS on_hand_after,
           v.stock_reserved - COALESCE(SUM(sm.delta_reserved) OVER newer, 0) AS reserved_after
    FROM stock_movements sm
    JOIN product_variants v ON v.id = sm.variant_id
    JOIN products p ON p.id = v.product_id
    WINDOW newer AS (PARTITION BY sm.variant_id ORDER BY sm.created_at DESC, sm.id DESC
                     ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING)
)
SELECT * FROM m`
	var where []string
	var args []any
	if f.Reason != "" {
		where = append(where, "reason = ?")
		args = append(args, f.Reason)
	}
	if f.Search != "" {
		pattern := "%" + escapeLike(f.Search) + "%"
		cond, a := model.AnyName("m.", pattern)
		where = append(where, "("+cond+" OR sku ILIKE ? OR note ILIKE ?)")
		args = append(append(args, a...), pattern, pattern)
	}
	if len(where) > 0 {
		query += "\nWHERE " + strings.Join(where, " AND ")
	}
	query += "\nORDER BY created_at DESC, id DESC\nLIMIT ? OFFSET ?"
	args = append(args, f.Limit+1, (f.Page-1)*f.Limit)

	var rows []ledgerRow
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.StockLedger{HasMore: len(rows) > f.Limit}
	if out.HasMore {
		rows = rows[:f.Limit]
	}
	out.Items = make([]entity.StockLedgerRow, len(rows))
	for i, row := range rows {
		mv := row.ToEntity()
		mv.OnHandAfter, mv.ReservedAfter = row.OnHandAfter, row.ReservedAfter
		out.Items[i] = entity.StockLedgerRow{
			StockMovement: mv, SKU: row.SKU, VariantLabel: row.VariantLabel,
			ProductID: row.ProductID, ProductName: row.ProductName,
		}
	}
	return out, nil
}

// escapeLike makes % and _ in a search term match literally.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
