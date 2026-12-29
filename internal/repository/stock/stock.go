package stock

import (
	"fmt"

	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.StockRepository = (*Repository)(nil)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

func (r *Repository) FindVariant(ctx context.Context, tx *gorm.DB, id string) (*entity.ProductVariant, error) {
	var m model.ProductVariant
	if err := tx.WithContext(ctx).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	v := m.ToEntity()
	return &v, nil
}

// AdjustOnHand is one conditional UPDATE, so concurrent adjustments and
// reservations cannot push stock below what is reserved (RFC 0004 §2).
func (r *Repository) AdjustOnHand(ctx context.Context, tx *gorm.DB, variantID string, delta int) (bool, error) {
	res := tx.WithContext(ctx).
		Model(&model.ProductVariant{}).
		Where("id = ? AND stock_on_hand + ? >= stock_reserved", variantID, delta).
		Updates(map[string]any{
			"stock_on_hand": gorm.Expr("stock_on_hand + ?", delta),
			"updated_at":    clock.Now(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *Repository) Record(ctx context.Context, tx *gorm.DB, m *entity.StockMovement) error {
	m.ID = utils.NewID()
	return tx.WithContext(ctx).Create(model.ToStockMovementModel(m)).Error
}

// movementRow is a ledger row with the stock right after it.
type movementRow struct {
	model.StockMovement
	OnHandAfter   int
	ReservedAfter int
}

func (r *Repository) Movements(ctx context.Context, tx *gorm.DB, variantID string, page, limit int) ([]entity.StockMovement, bool, error) {
	// The window sums every newer movement, so current stock minus that sum
	// is the stock right after each row. It runs before LIMIT/OFFSET, so a
	// later page still counts the rows of earlier pages.
	var rows []movementRow
	err := tx.WithContext(ctx).Raw(`
SELECT m.*,
       v.stock_on_hand  - COALESCE(SUM(m.delta_on_hand)  OVER newer, 0) AS on_hand_after,
       v.stock_reserved - COALESCE(SUM(m.delta_reserved) OVER newer, 0) AS reserved_after
FROM stock_movements m
JOIN product_variants v ON v.id = m.variant_id
WHERE m.variant_id = ?
WINDOW newer AS (ORDER BY m.created_at DESC, m.id DESC ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING)
ORDER BY m.created_at DESC, m.id DESC
LIMIT ? OFFSET ?`, variantID, limit+1, (page-1)*limit).Scan(&rows).Error
	if err != nil {
		return nil, false, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	out := make([]entity.StockMovement, len(rows))
	for i, row := range rows {
		out[i] = row.ToEntity()
		out[i].OnHandAfter, out[i].ReservedAfter = row.OnHandAfter, row.ReservedAfter
	}
	return out, hasMore, nil
}

func (r *Repository) Reserve(ctx context.Context, tx *gorm.DB, variantID string, qty int) (bool, error) {
	res := tx.WithContext(ctx).
		Model(&model.ProductVariant{}).
		Where("id = ? AND is_active AND stock_on_hand - stock_reserved >= ?", variantID, qty).
		Updates(map[string]any{
			"stock_reserved": gorm.Expr("stock_reserved + ?", qty),
			"updated_at":     clock.Now(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *Repository) Release(ctx context.Context, tx *gorm.DB, variantID string, qty int) error {
	return r.mustOne(tx.WithContext(ctx).
		Model(&model.ProductVariant{}).
		Where("id = ? AND stock_reserved >= ?", variantID, qty).
		Updates(map[string]any{
			"stock_reserved": gorm.Expr("stock_reserved - ?", qty),
			"updated_at":     clock.Now(),
		}), variantID)
}

func (r *Repository) Commit(ctx context.Context, tx *gorm.DB, variantID string, qty int) error {
	return r.mustOne(tx.WithContext(ctx).
		Model(&model.ProductVariant{}).
		Where("id = ? AND stock_reserved >= ? AND stock_on_hand >= ?", variantID, qty, qty).
		Updates(map[string]any{
			"stock_on_hand":  gorm.Expr("stock_on_hand - ?", qty),
			"stock_reserved": gorm.Expr("stock_reserved - ?", qty),
			"updated_at":     clock.Now(),
		}), variantID)
}

// mustOne fails when the update touched no row: the ledger would no longer
// match the stock columns, which must never pass silently.
func (r *Repository) mustOne(res *gorm.DB, variantID string) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("stock of variant %s does not hold the reservation", variantID)
	}
	return nil
}
