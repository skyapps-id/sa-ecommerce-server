// Package stock stores what the posting engine writes (RFC 0010 §3–4):
// stock cells, the ledger, FIFO layers, batches and order allocations.
package stock

import (
	"context"
	"errors"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

var _ repository.StockRepository = (*Repository)(nil)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

// nilUUID stands in for a NULL batch_id in the COALESCE unique index.
const nilUUID = "00000000-0000-0000-0000-000000000000"

func (r *Repository) VariantInfo(ctx context.Context, tx *gorm.DB, variantIDs []string) (map[string]repository.VariantStockInfo, error) {
	out := map[string]repository.VariantStockInfo{}
	if len(variantIDs) == 0 {
		return out, nil
	}
	var rows []repository.VariantStockInfo
	if err := tx.WithContext(ctx).
		Table("product_variants v").
		Select(`v.id AS variant_id, v.product_id, p.name AS product_name, v.sku, `+model.VariantLabelSQL+` AS variant_label,
			p.cost_method, p.is_lot_tracked AS lot_tracked, v.uom_id AS base_unit_id, v.is_active`).
		Joins("JOIN products p ON p.id = v.product_id").
		Where("v.id IN ?", variantIDs).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, x := range rows {
		out[x.VariantID] = x
	}
	return out, nil
}

func (r *Repository) UnitFactor(ctx context.Context, tx *gorm.DB, variantID, unitID string) (decimal.Decimal, bool, bool, error) {
	var rows []struct {
		Factor       decimal.Decimal
		AllowDecimal bool
	}
	if err := tx.WithContext(ctx).Raw(`
SELECT 1::numeric AS factor, u.allow_decimal FROM product_variants v JOIN units_of_measure u ON u.id = v.uom_id
WHERE v.id = ? AND v.uom_id = ?
UNION ALL
SELECT vu.factor, u.allow_decimal FROM product_variant_units vu JOIN units_of_measure u ON u.id = vu.uom_id
WHERE vu.variant_id = ? AND vu.uom_id = ?`, variantID, unitID, variantID, unitID).Scan(&rows).Error; err != nil {
		return decimal.Zero, false, false, err
	}
	if len(rows) == 0 {
		return decimal.Zero, false, false, nil
	}
	return rows[0].Factor, rows[0].AllowDecimal, true, nil
}

const ensureSQL = `INSERT INTO stock_balances (id, variant_id, warehouse_id, batch_id)
	VALUES (gen_random_uuid(), ?, ?, ?)
	ON CONFLICT (variant_id, warehouse_id, COALESCE(batch_id, '` + nilUUID + `'::uuid)) DO NOTHING`

func (r *Repository) EnsureCell(ctx context.Context, tx *gorm.DB, variantID, warehouseID string, batchID *string) error {
	// Raw: ON CONFLICT targets the COALESCE(batch_id, …) expression index.
	return tx.WithContext(ctx).Exec(ensureSQL, variantID, warehouseID, batchID).Error
}

// LockCells locks every cell (all batches) of variant × warehouse, in batch
// order so two postings on the same pair cannot deadlock.
func (r *Repository) LockCells(ctx context.Context, tx *gorm.DB, variantID, warehouseID string) ([]entity.Balance, error) {
	var rows []model.StockBalance
	if err := tx.WithContext(ctx).
		Table("stock_balances b").
		Select("b.*, sb.batch_code, sb.expiry_date").
		Joins("LEFT JOIN stock_batches sb ON sb.id = b.batch_id").
		Where("b.variant_id = ? AND b.warehouse_id = ?", variantID, warehouseID).
		Order("COALESCE(b.batch_id, '" + nilUUID + "'::uuid)").
		Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "b"}}).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.Balance, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
	}
	return out, nil
}

func (r *Repository) SaveCell(ctx context.Context, tx *gorm.DB, b *entity.Balance, at time.Time) error {
	return tx.WithContext(ctx).
		Model(&model.StockBalance{}).
		Where("id = ?", b.ID).
		Updates(map[string]any{
			"qty_on_hand":      b.OnHand,
			"qty_reserved":     b.Reserved,
			"avg_cost":         b.AvgCost,
			"last_movement_at": at,
			"updated_at":       clock.Now(),
		}).Error
}

func (r *Repository) OnHand(ctx context.Context, tx *gorm.DB, variantID, warehouseID string, batchID *string) (decimal.Decimal, error) {
	var q decimal.NullDecimal
	if err := tx.WithContext(ctx).
		Model(&model.StockBalance{}).
		Select("qty_on_hand").
		Where("variant_id = ? AND warehouse_id = ?", variantID, warehouseID).
		Where("COALESCE(batch_id, '"+nilUUID+"'::uuid) = COALESCE(?::uuid, '"+nilUUID+"'::uuid)", batchID).
		Scan(&q).Error; err != nil {
		return decimal.Zero, err
	}
	if !q.Valid {
		return decimal.Zero, nil
	}
	return q.Decimal, nil
}

func (r *Repository) CreateMovement(ctx context.Context, tx *gorm.DB, m *entity.Movement) error {
	return tx.WithContext(ctx).Create(model.ToStockMovementModel(m)).Error
}

func (r *Repository) MovementsByIDs(ctx context.Context, tx *gorm.DB, ids []string) ([]entity.Movement, error) {
	var rows []model.StockMovement
	if err := tx.WithContext(ctx).Where("id IN ?", ids).Order("occurred_at, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	return toMovements(rows), nil
}

func (r *Repository) MovementsByReference(ctx context.Context, tx *gorm.DB, refType, refID string) ([]entity.Movement, error) {
	var rows []model.StockMovement
	if err := tx.WithContext(ctx).
		Where("reference_type = ? AND reference_id = ?", refType, refID).
		Order("occurred_at, id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return toMovements(rows), nil
}

func (r *Repository) HasMovements(ctx context.Context, tx *gorm.DB, productID string) (bool, error) {
	var ok bool
	err := tx.WithContext(ctx).Raw(`SELECT EXISTS (
SELECT 1 FROM stock_movements m JOIN product_variants v ON v.id = m.variant_id WHERE v.product_id = ?)`, productID).
		Scan(&ok).Error
	return ok, err
}

func toMovements(rows []model.StockMovement) []entity.Movement {
	out := make([]entity.Movement, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
	}
	return out
}

func (r *Repository) CreateLayer(ctx context.Context, tx *gorm.DB, l *entity.CostLayer) error {
	return tx.WithContext(ctx).Create(&model.StockCostLayer{ID: l.ID, VariantID: l.VariantID, WarehouseID: l.WarehouseID,
		BatchID: l.BatchID, ReceiptMovementID: l.ReceiptMovementID, UnitCost: l.UnitCost, QtyRemaining: l.QtyRemaining,
		ReceivedAt: l.ReceivedAt}).Error
}

func (r *Repository) LockOpenLayers(ctx context.Context, tx *gorm.DB, variantID, warehouseID string, batchID *string) ([]entity.CostLayer, error) {
	query := tx.WithContext(ctx).Where("variant_id = ? AND warehouse_id = ? AND qty_remaining > 0", variantID, warehouseID)
	if batchID == nil {
		query = query.Where("batch_id IS NULL")
	} else {
		query = query.Where("batch_id = ?", *batchID)
	}
	var rows []model.StockCostLayer
	if err := query.Order("received_at, id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&rows).Error; err != nil {
		return nil, err
	}
	return toLayers(rows), nil
}

func (r *Repository) LockLayers(ctx context.Context, tx *gorm.DB, ids []string) ([]entity.CostLayer, error) {
	var rows []model.StockCostLayer
	if err := tx.WithContext(ctx).Where("id IN ?", ids).Order("id").
		Clauses(clause.Locking{Strength: "UPDATE"}).Find(&rows).Error; err != nil {
		return nil, err
	}
	return toLayers(rows), nil
}

func (r *Repository) SetLayerQty(ctx context.Context, tx *gorm.DB, id string, qty decimal.Decimal) error {
	return tx.WithContext(ctx).Model(&model.StockCostLayer{}).Where("id = ?", id).Update("qty_remaining", qty).Error
}

func (r *Repository) CreateConsumption(ctx context.Context, tx *gorm.DB, c *entity.LayerConsumption) error {
	return tx.WithContext(ctx).Create(&model.StockLayerConsumption{MovementID: c.MovementID, LayerID: c.LayerID,
		Qty: c.Qty, UnitCost: c.UnitCost}).Error
}

func (r *Repository) Consumptions(ctx context.Context, tx *gorm.DB, movementID string) ([]entity.LayerConsumption, error) {
	var rows []model.StockLayerConsumption
	if err := tx.WithContext(ctx).Where("movement_id = ?", movementID).Order("layer_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.LayerConsumption, len(rows))
	for i, x := range rows {
		out[i] = entity.LayerConsumption{MovementID: x.MovementID, LayerID: x.LayerID, Qty: x.Qty, UnitCost: x.UnitCost}
	}
	return out, nil
}

func toLayers(rows []model.StockCostLayer) []entity.CostLayer {
	out := make([]entity.CostLayer, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
	}
	return out
}

func (r *Repository) CreateBatch(ctx context.Context, tx *gorm.DB, b *entity.Batch) error {
	return tx.WithContext(ctx).Create(&model.StockBatch{ID: b.ID, VariantID: b.VariantID, BatchCode: b.BatchCode,
		ExpiryDate: b.ExpiryDate, MfgDate: b.MfgDate, ReceivedDate: b.ReceivedDate}).Error
}

func (r *Repository) GetBatch(ctx context.Context, tx *gorm.DB, id string) (*entity.Batch, error) {
	var m model.StockBatch
	if err := tx.WithContext(ctx).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) FindBatchByCode(ctx context.Context, tx *gorm.DB, variantID, code string) (*entity.Batch, error) {
	var m model.StockBatch
	err := tx.WithContext(ctx).Where("variant_id = ? AND lower(batch_code) = lower(?)", variantID, code).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) OnlineWarehouseID(ctx context.Context, tx *gorm.DB) (string, error) {
	var ids []string
	if err := tx.WithContext(ctx).Model(&model.Warehouse{}).Where("is_online").Limit(1).Pluck("id", &ids).Error; err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", errors.New("no online warehouse")
	}
	return ids[0], nil
}

func (r *Repository) SaveAllocations(ctx context.Context, tx *gorm.DB, a []entity.OrderAllocation) error {
	if len(a) == 0 {
		return nil
	}
	rows := make([]model.OrderItemAllocation, len(a))
	for i, x := range a {
		rows[i] = model.OrderItemAllocation{ID: x.ID, OrderItemID: x.OrderItemID, VariantID: x.VariantID,
			WarehouseID: x.WarehouseID, BatchID: x.BatchID, QtyBase: x.QtyBase}
	}
	return tx.WithContext(ctx).Create(&rows).Error
}

func (r *Repository) Allocations(ctx context.Context, tx *gorm.DB, orderID string) ([]entity.OrderAllocation, error) {
	var rows []model.OrderItemAllocation
	if err := tx.WithContext(ctx).
		Where("order_item_id IN (SELECT id FROM order_items WHERE order_id = ?)", orderID).
		Order("variant_id, warehouse_id, batch_id").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.OrderAllocation, len(rows))
	for i, x := range rows {
		out[i] = entity.OrderAllocation{ID: x.ID, OrderItemID: x.OrderItemID, VariantID: x.VariantID,
			WarehouseID: x.WarehouseID, BatchID: x.BatchID, QtyBase: x.QtyBase}
	}
	return out, nil
}

func (r *Repository) DeleteAllocations(ctx context.Context, tx *gorm.DB, orderID string) error {
	return tx.WithContext(ctx).
		Where("order_item_id IN (SELECT id FROM order_items WHERE order_id = ?)", orderID).
		Delete(&model.OrderItemAllocation{}).Error
}

func (r *Repository) SetItemCogs(ctx context.Context, tx *gorm.DB, itemID string, cogs decimal.Decimal) error {
	return tx.WithContext(ctx).Table("order_items").Where("id = ?", itemID).Update("cogs_amount", cogs).Error
}

// Numbering issues document numbers (SA-POS RFC-003 Bagian 3).
type Numbering struct{}

var _ repository.NumberingRepository = (*Numbering)(nil)

func NewNumbering() *Numbering { return &Numbering{} }

func (n *Numbering) Config(ctx context.Context, tx *gorm.DB, docType entity.DocType) (*entity.NumberConfig, error) {
	var m model.NumberConfig
	if err := tx.WithContext(ctx).Where("doc_type = ?", string(docType)).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (n *Numbering) Next(ctx context.Context, tx *gorm.DB, docType entity.DocType, periodKey string, start, increment int) (int, error) {
	var last int
	err := tx.WithContext(ctx).Raw(`
INSERT INTO document_sequences (doc_type, period_key, last_number) VALUES (?, ?, ?)
ON CONFLICT (doc_type, period_key)
DO UPDATE SET last_number = document_sequences.last_number + ?, updated_at = now()
RETURNING last_number`, string(docType), periodKey, start, increment).Scan(&last).Error
	return last, err
}
