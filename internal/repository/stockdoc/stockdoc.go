// Package stockdoc stores the stock documents of RFC 0010 §9: adjustments,
// stock counts (opname) and transfers.
package stockdoc

import (
	"context"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

var _ repository.StockDocRepository = (*Repository)(nil)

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

// header holds the joined display names shared by every document header.
type header struct {
	Warehouse    string
	Dest         string
	CategoryName string
	CreatedName  string
	PostedName   string
}

// list runs a document list. whCol is the warehouse column the filter and the
// display use; destCol is set for transfers.
func (r *Repository) list(ctx context.Context, table, lineTable, fk, whCol, destCol string, f entity.StockDocFilter) (*entity.StockDocList, error) {
	dest, destBranch := "''", "''"
	if destCol != "" {
		dest, destBranch = "dw.name", "(SELECT br.name FROM branches br WHERE br.id = dw.branch_id)"
	}
	q := r.db.WithContext(ctx).Table(table + " d").
		Select(`d.id, d.number, w.name AS warehouse, ` + dest + ` AS dest,
			(SELECT br.name FROM branches br WHERE br.id = w.branch_id) AS branch, ` + destBranch + ` AS dest_branch, d.business_date, d.status, d.notes,
			(SELECT count(*) FROM ` + lineTable + ` l WHERE l.` + fk + ` = d.id) AS lines,
			COALESCE(a.name, '') AS created_name, d.created_at, d.posted_at`).
		Joins("JOIN warehouses w ON w.id = d." + whCol).
		Joins("LEFT JOIN admins a ON a.id = d.created_by")
	if destCol != "" {
		q = q.Joins("JOIN warehouses dw ON dw.id = d." + destCol)
	}
	if destCol != "" {
		// Both ends see it.
		if cond := branch.Cond(ctx, "d.source_branch_id"); cond != "TRUE" {
			q = q.Where(cond + " OR " + branch.Cond(ctx, "d.dest_branch_id"))
		}
	} else {
		q = branch.Where(ctx, q, "d.branch_id")
	}
	if len(f.Statuses) > 0 {
		q = q.Where("d.status IN ?", f.Statuses)
	}
	if f.WarehouseID != "" {
		if destCol != "" {
			q = q.Where("(d."+whCol+" = ? OR d."+destCol+" = ?)", f.WarehouseID, f.WarehouseID)
		} else {
			q = q.Where("d."+whCol+" = ?", f.WarehouseID)
		}
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where("(d.number ILIKE ? OR d.notes ILIKE ?)", p, p)
	}
	var rows []entity.StockDocSummary
	if err := q.Order("d.created_at DESC, d.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.StockDocList{Items: rows}
	if len(rows) > f.Limit {
		out.Items, out.HasMore = rows[:f.Limit], true
	}
	if out.Items == nil {
		out.Items = []entity.StockDocSummary{}
	}
	return out, nil
}

func (r *Repository) header(db *gorm.DB, table, id, whCol, destCol string) (header, error) {
	dest, cat := "''", "''"
	q := db.Table(table + " d").Joins("JOIN warehouses w ON w.id = d." + whCol).
		Joins("LEFT JOIN admins ca ON ca.id = d.created_by").
		Joins("LEFT JOIN admins pa ON pa.id = d.posted_by")
	if destCol != "" {
		dest = "dw.name"
		q = q.Joins("JOIN warehouses dw ON dw.id = d." + destCol)
	}
	if table == "stock_opnames" {
		cat = "COALESCE(c.name, '')"
		q = q.Joins("LEFT JOIN categories c ON c.id = d.category_id")
	}
	var h header
	err := q.Select(`w.name AS warehouse, `+dest+` AS dest, `+cat+` AS category_name,
		COALESCE(ca.name, '') AS created_name, COALESCE(pa.name, '') AS posted_name`).
		Where("d.id = ?", id).Scan(&h).Error
	return h, err
}

// items reads the display side of a document's lines, keyed by line id.
func items(db *gorm.DB, lineTable, fk, id string) (map[string]entity.DocLineItem, error) {
	var rows []model.DocLineRow
	if err := db.Table(lineTable+" l").
		Select(`l.id AS line_id, p.id AS product_id, p.name AS product_name, v.sku, `+model.VariantLabelSQL+` AS variant_label,
			u.code AS unit_code, b.batch_code, b.expiry_date, p.is_lot_tracked AS lot_tracked`).
		Joins("JOIN product_variants v ON v.id = l.variant_id").
		Joins("JOIN products p ON p.id = v.product_id").
		Joins("JOIN units_of_measure u ON u.id = l.uom_id").
		Joins("LEFT JOIN stock_batches b ON b.id = l.batch_id").
		Where("l."+fk+" = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]entity.DocLineItem, len(rows))
	for i := range rows {
		out[rows[i].LineID] = rows[i].ToEntity()
	}
	return out, nil
}

func lockHeader(q *gorm.DB, lock bool) *gorm.DB {
	if lock {
		return q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return q
}

// --- Adjustments --------------------------------------------------------------

func (r *Repository) ListAdjustments(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error) {
	return r.list(ctx, "stock_adjustments", "stock_adjustment_lines", "stock_adjustment_id", "warehouse_id", "", f)
}

func (r *Repository) GetAdjustment(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StockAdjustment, error) {
	db := r.conn(ctx, tx)
	var m model.StockAdjustment
	if err := branch.Owned(ctx, lockHeader(db, lock), "branch_id").Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	h, err := r.header(db, "stock_adjustments", id, "warehouse_id", "")
	if err != nil {
		return nil, err
	}
	var lines []model.StockAdjustmentLine
	if err := db.Where("stock_adjustment_id = ?", id).Order("line_number").Find(&lines).Error; err != nil {
		return nil, err
	}
	its, err := items(db, "stock_adjustment_lines", "stock_adjustment_id", id)
	if err != nil {
		return nil, err
	}
	a := &entity.StockAdjustment{ID: m.ID, Number: m.Number, WarehouseID: m.WarehouseID, Warehouse: h.Warehouse,
		BusinessDate: m.BusinessDate, Status: entity.DocStatus(m.Status), Notes: m.Notes, CreatedBy: m.CreatedBy,
		CreatedName: h.CreatedName, PostedBy: m.PostedBy, PostedName: h.PostedName, PostedAt: m.PostedAt,
		CreatedAt: m.CreatedAt, Lines: make([]entity.AdjustmentLine, len(lines))}
	for i, l := range lines {
		a.Lines[i] = entity.AdjustmentLine{ID: l.ID, LineNumber: l.LineNumber, VariantID: l.VariantID, BatchID: l.BatchID,
			UnitID: l.UomID, Factor: l.Factor, Reason: entity.AdjustmentReason(l.Reason), Qty: l.Qty,
			UnitCost: l.UnitCost, Notes: l.Notes, Item: its[l.ID]}
	}
	return a, nil
}

func (r *Repository) SaveAdjustment(ctx context.Context, tx *gorm.DB, a *entity.StockAdjustment, create bool) error {
	db := tx.WithContext(ctx)
	now := clock.Now()
	if create {
		m := model.StockAdjustment{ID: a.ID, WarehouseID: a.WarehouseID, BusinessDate: a.BusinessDate,
			Status: string(a.Status), Notes: a.Notes, CreatedBy: a.CreatedBy, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&m).Error; err != nil {
			return err
		}
	} else {
		if err := db.Model(&model.StockAdjustment{}).Where("id = ?", a.ID).Updates(map[string]any{
			"warehouse_id": a.WarehouseID, "business_date": a.BusinessDate, "notes": a.Notes, "updated_at": now,
		}).Error; err != nil {
			return err
		}
		if err := db.Where("stock_adjustment_id = ?", a.ID).Delete(&model.StockAdjustmentLine{}).Error; err != nil {
			return err
		}
	}
	lines := make([]model.StockAdjustmentLine, len(a.Lines))
	for i, l := range a.Lines {
		lines[i] = model.StockAdjustmentLine{ID: l.ID, StockAdjustmentID: a.ID, LineNumber: l.LineNumber,
			VariantID: l.VariantID, BatchID: l.BatchID, UomID: l.UnitID, Factor: l.Factor, Reason: string(l.Reason),
			Qty: l.Qty, UnitCost: l.UnitCost, Notes: l.Notes}
	}
	if len(lines) == 0 {
		return nil
	}
	return db.Create(&lines).Error
}

func setStatus(ctx context.Context, tx *gorm.DB, table, id string, number *string, status entity.DocStatus, postedBy *string, postedAt *time.Time) error {
	return tx.WithContext(ctx).Table(table).Where("id = ?", id).Updates(map[string]any{
		"number": number, "status": string(status), "posted_by": postedBy, "posted_at": postedAt, "updated_at": clock.Now(),
	}).Error
}

func (r *Repository) SetAdjustmentStatus(ctx context.Context, tx *gorm.DB, a *entity.StockAdjustment) error {
	return setStatus(ctx, tx, "stock_adjustments", a.ID, a.Number, a.Status, a.PostedBy, a.PostedAt)
}

func (r *Repository) DeleteAdjustment(ctx context.Context, tx *gorm.DB, id string) error {
	db := tx.WithContext(ctx)
	if err := db.Where("stock_adjustment_id = ?", id).Delete(&model.StockAdjustmentLine{}).Error; err != nil {
		return err
	}
	return db.Where("id = ?", id).Delete(&model.StockAdjustment{}).Error
}

// --- Stock counts ---------------------------------------------------------------

func (r *Repository) ListOpnames(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error) {
	return r.list(ctx, "stock_opnames", "stock_opname_lines", "stock_opname_id", "warehouse_id", "", f)
}

func (r *Repository) GetOpname(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StockOpname, error) {
	db := r.conn(ctx, tx)
	var m model.StockOpname
	if err := branch.Owned(ctx, lockHeader(db, lock), "branch_id").Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	h, err := r.header(db, "stock_opnames", id, "warehouse_id", "")
	if err != nil {
		return nil, err
	}
	var lines []model.StockOpnameLine
	if err := db.Where("stock_opname_id = ?", id).Order("counted_at, id").Find(&lines).Error; err != nil {
		return nil, err
	}
	its, err := items(db, "stock_opname_lines", "stock_opname_id", id)
	if err != nil {
		return nil, err
	}
	o := &entity.StockOpname{ID: m.ID, Number: m.Number, WarehouseID: m.WarehouseID, Warehouse: h.Warehouse,
		BusinessDate: m.BusinessDate, Scope: entity.OpnameScope(m.Scope), CategoryID: m.CategoryID,
		CategoryName: h.CategoryName, Status: entity.DocStatus(m.Status), Notes: m.Notes, CreatedBy: m.CreatedBy,
		CreatedName: h.CreatedName, PostedBy: m.PostedBy, PostedName: h.PostedName, PostedAt: m.PostedAt,
		CreatedAt: m.CreatedAt, Lines: make([]entity.OpnameLine, len(lines))}
	for i, l := range lines {
		o.Lines[i] = entity.OpnameLine{ID: l.ID, VariantID: l.VariantID, BatchID: l.BatchID, UnitID: l.UomID,
			Factor: l.Factor, SystemQty: l.SystemQty, CountedQty: l.CountedQty, CountedAt: l.CountedAt,
			CountedBy: l.CountedBy, UnitCost: l.UnitCost, Item: its[l.ID]}
	}
	return o, nil
}

func (r *Repository) CreateOpname(ctx context.Context, tx *gorm.DB, o *entity.StockOpname) error {
	now := clock.Now()
	return tx.WithContext(ctx).Create(&model.StockOpname{ID: o.ID, WarehouseID: o.WarehouseID,
		BusinessDate: o.BusinessDate, Scope: string(o.Scope), CategoryID: o.CategoryID, Status: string(o.Status),
		Notes: o.Notes, CreatedBy: o.CreatedBy, CreatedAt: now, UpdatedAt: now}).Error
}

func (r *Repository) UpdateOpname(ctx context.Context, tx *gorm.DB, o *entity.StockOpname) error {
	return tx.WithContext(ctx).Model(&model.StockOpname{}).Where("id = ?", o.ID).Updates(map[string]any{
		"business_date": o.BusinessDate, "notes": o.Notes, "updated_at": clock.Now(),
	}).Error
}

const nilUUID = "00000000-0000-0000-0000-000000000000"

// UpsertOpnameLine records a count; counting the same cell again replaces it.
func (r *Repository) UpsertOpnameLine(ctx context.Context, tx *gorm.DB, opnameID string, l *entity.OpnameLine) error {
	return tx.WithContext(ctx).Exec(`
INSERT INTO stock_opname_lines (id, stock_opname_id, variant_id, batch_id, uom_id, factor, system_qty, counted_qty, counted_at, counted_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (stock_opname_id, variant_id, COALESCE(batch_id, '`+nilUUID+`'::uuid)) DO UPDATE SET
    uom_id = EXCLUDED.uom_id, factor = EXCLUDED.factor, system_qty = EXCLUDED.system_qty,
    counted_qty = EXCLUDED.counted_qty, counted_at = EXCLUDED.counted_at, counted_by = EXCLUDED.counted_by`,
		l.ID, opnameID, l.VariantID, l.BatchID, l.UnitID, l.Factor, l.SystemQty, l.CountedQty, l.CountedAt, l.CountedBy).Error
}

func (r *Repository) DeleteOpnameLine(ctx context.Context, tx *gorm.DB, opnameID, lineID string) error {
	return tx.WithContext(ctx).Where("stock_opname_id = ? AND id = ?", opnameID, lineID).
		Delete(&model.StockOpnameLine{}).Error
}

// SetOpnameStatus also keeps the cost each posted line moved at.
func (r *Repository) SetOpnameStatus(ctx context.Context, tx *gorm.DB, o *entity.StockOpname) error {
	for _, l := range o.Lines {
		if l.UnitCost == nil {
			continue
		}
		if err := tx.WithContext(ctx).Model(&model.StockOpnameLine{}).Where("id = ?", l.ID).
			Update("unit_cost", l.UnitCost).Error; err != nil {
			return err
		}
	}
	return setStatus(ctx, tx, "stock_opnames", o.ID, o.Number, o.Status, o.PostedBy, o.PostedAt)
}

func (r *Repository) DeleteOpname(ctx context.Context, tx *gorm.DB, id string) error {
	// Lines go with ON DELETE CASCADE.
	return tx.WithContext(ctx).Where("id = ?", id).Delete(&model.StockOpname{}).Error
}

type opnameItemRow struct {
	VariantID    string
	ProductName  string
	SKU          string `gorm:"column:sku"`
	VariantLabel string
	UnitID       string
	UnitCode     string
	LotTracked   bool
	OnHand       decimal.Decimal
	Counted      bool
}

func (r *Repository) OpnameItems(ctx context.Context, o *entity.StockOpname, search string, uncountedOnly bool, limit int) ([]entity.OpnameItem, error) {
	q := r.db.WithContext(ctx).Table("product_variants v").
		Select(`v.id AS variant_id, p.name AS product_name, v.sku, `+model.VariantLabelSQL+` AS variant_label,
			v.uom_id AS unit_id, u.code AS unit_code, p.is_lot_tracked AS lot_tracked,
			COALESCE((SELECT sum(b.qty_on_hand) FROM stock_balances b WHERE b.variant_id = v.id AND b.warehouse_id = ?), 0) AS on_hand,
			EXISTS (SELECT 1 FROM stock_opname_lines l WHERE l.stock_opname_id = ? AND l.variant_id = v.id) AS counted`,
			o.WarehouseID, o.ID).
		Joins("JOIN products p ON p.id = v.product_id").
		Joins("JOIN units_of_measure u ON u.id = v.uom_id").
		Where("v.is_active")
	switch o.Scope {
	case entity.ScopeCategory:
		q = q.Where("p.category_id = ?", o.CategoryID)
	case entity.ScopeItems:
		// Free choice: any item may be added; the list is a picker.
	}
	if search != "" {
		cond, args := model.AnyName("p.", "%"+escapeLike(search)+"%")
		args = append(args, "%"+escapeLike(search)+"%")
		q = q.Where("("+cond+" OR v.sku ILIKE ?)", args...)
	}
	if uncountedOnly {
		q = q.Where("NOT EXISTS (SELECT 1 FROM stock_opname_lines l WHERE l.stock_opname_id = ? AND l.variant_id = v.id)", o.ID)
	}
	var rows []opnameItemRow
	if err := q.Order("p.name, v.sort_order, v.sku").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.OpnameItem, len(rows))
	for i, x := range rows {
		out[i] = entity.OpnameItem{VariantID: x.VariantID, ProductName: x.ProductName, SKU: x.SKU,
			VariantLabel: x.VariantLabel, UnitID: x.UnitID, UnitCode: x.UnitCode, LotTracked: x.LotTracked,
			OnHand: x.OnHand, Counted: x.Counted}
	}
	return out, nil
}

// --- Transfers ------------------------------------------------------------------

func (r *Repository) ListTransfers(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error) {
	return r.list(ctx, "stock_transfers", "stock_transfer_lines", "stock_transfer_id", "source_warehouse_id",
		"dest_warehouse_id", f)
}

func (r *Repository) GetTransfer(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StockTransfer, error) {
	db := r.conn(ctx, tx)
	q := lockHeader(db, lock)
	if cond := branch.OwnedCond(ctx, "source_branch_id"); cond != "TRUE" {
		q = q.Where(cond + " OR " + branch.OwnedCond(ctx, "dest_branch_id"))
	}
	var m model.StockTransfer
	if err := q.Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	h, err := r.header(db, "stock_transfers", id, "source_warehouse_id", "dest_warehouse_id")
	if err != nil {
		return nil, err
	}
	var lines []model.StockTransferLine
	if err := db.Where("stock_transfer_id = ?", id).Order("line_number").Find(&lines).Error; err != nil {
		return nil, err
	}
	its, err := items(db, "stock_transfer_lines", "stock_transfer_id", id)
	if err != nil {
		return nil, err
	}
	t := &entity.StockTransfer{ID: m.ID, Number: m.Number, SourceID: m.SourceWarehouseID, Source: h.Warehouse,
		DestID: m.DestWarehouseID, Dest: h.Dest, BusinessDate: m.BusinessDate, Status: entity.DocStatus(m.Status),
		Notes: m.Notes, CreatedBy: m.CreatedBy, CreatedName: h.CreatedName, PostedBy: m.PostedBy,
		PostedName: h.PostedName, PostedAt: m.PostedAt, CreatedAt: m.CreatedAt,
		Lines: make([]entity.TransferLine, len(lines))}
	for i, l := range lines {
		t.Lines[i] = entity.TransferLine{ID: l.ID, LineNumber: l.LineNumber, VariantID: l.VariantID, BatchID: l.BatchID,
			UnitID: l.UomID, Factor: l.Factor, Qty: l.Qty, UnitCost: l.UnitCost, Item: its[l.ID]}
	}
	return t, nil
}

func (r *Repository) SaveTransfer(ctx context.Context, tx *gorm.DB, t *entity.StockTransfer, create bool) error {
	db := tx.WithContext(ctx)
	now := clock.Now()
	if create {
		if err := db.Create(&model.StockTransfer{ID: t.ID, SourceWarehouseID: t.SourceID, DestWarehouseID: t.DestID,
			BusinessDate: t.BusinessDate, Status: string(t.Status), Notes: t.Notes, CreatedBy: t.CreatedBy,
			CreatedAt: now, UpdatedAt: now}).Error; err != nil {
			return err
		}
	} else {
		if err := db.Model(&model.StockTransfer{}).Where("id = ?", t.ID).Updates(map[string]any{
			"source_warehouse_id": t.SourceID, "dest_warehouse_id": t.DestID, "business_date": t.BusinessDate,
			"notes": t.Notes, "updated_at": now,
		}).Error; err != nil {
			return err
		}
		if err := db.Where("stock_transfer_id = ?", t.ID).Delete(&model.StockTransferLine{}).Error; err != nil {
			return err
		}
	}
	lines := make([]model.StockTransferLine, len(t.Lines))
	for i, l := range t.Lines {
		lines[i] = model.StockTransferLine{ID: l.ID, StockTransferID: t.ID, LineNumber: l.LineNumber,
			VariantID: l.VariantID, BatchID: l.BatchID, UomID: l.UnitID, Factor: l.Factor, Qty: l.Qty}
	}
	if len(lines) == 0 {
		return nil
	}
	return db.Create(&lines).Error
}

// SetTransferStatus also keeps the cost each posted line moved at.
func (r *Repository) SetTransferStatus(ctx context.Context, tx *gorm.DB, t *entity.StockTransfer) error {
	for _, l := range t.Lines {
		if l.UnitCost == nil {
			continue
		}
		if err := tx.WithContext(ctx).Model(&model.StockTransferLine{}).Where("id = ?", l.ID).
			Update("unit_cost", l.UnitCost).Error; err != nil {
			return err
		}
	}
	return setStatus(ctx, tx, "stock_transfers", t.ID, t.Number, t.Status, t.PostedBy, t.PostedAt)
}

func (r *Repository) DeleteTransfer(ctx context.Context, tx *gorm.DB, id string) error {
	db := tx.WithContext(ctx)
	if err := db.Where("stock_transfer_id = ?", id).Delete(&model.StockTransferLine{}).Error; err != nil {
		return err
	}
	return db.Where("id = ?", id).Delete(&model.StockTransfer{}).Error
}
