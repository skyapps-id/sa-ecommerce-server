// Package inventory reads stock for the admin (RFC 0010 §12) and keeps
// warehouses and units of measure.
package inventory

import (
	"context"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/barcode"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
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

func (r *Repository) conn(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

// escapeLike makes % and _ in a search term match literally.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// matchVariant matches a product name (any language) or a SKU. A term in
// barcode format, as a scanner types it, only matches that exact barcode, or
// the exact SKU for shops that use the barcode as their SKU.
func matchVariant(term string) (string, []any) {
	if barcode.Is(term) {
		return "(v.barcode IN ? OR v.sku = ?)", []any{barcode.Forms(term), term}
	}
	pattern := "%" + escapeLike(term) + "%"
	cond, args := model.AnyName("p.", pattern)
	return "(" + cond + " OR v.sku ILIKE ?)", append(args, pattern)
}

// splitList reads a string_agg column joined with chr(31).
func splitList(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\x1f")
}

// --- Stock list -------------------------------------------------------------------

// stockWith reads each variant's stock in the chosen warehouses, or allScope,
// from stock_variant_totals, which triggers keep in step with stock_balances.
// %CELLS% limits the batch cells behind the nearest expiry, %WHERE% the variants.
// Placeholders, in order: the warehouses (only with %CELLS%), the scopes, %WHERE%.
const stockWith = `
WITH s AS (
    SELECT v.id AS variant_id, v.sku, COALESCE(v.barcode, '') AS barcode, v.is_active, v.sort_order,
           p.id AS product_id, p.name AS product_name, p.status AS product_status,
           p.is_lot_tracked AS lot_tracked, p.cost_method,
           COALESCE(p.min_stock_qty, stock_low_threshold()) AS min_stock,
           u.code AS unit_code, v.price, v.last_purchase_cost,
           COALESCE((SELECT string_agg(o.code, chr(31) ORDER BY vu.factor, o.code) FROM product_variant_units vu
               JOIN units_of_measure o ON o.id = vu.uom_id WHERE vu.variant_id = v.id), '') AS other_units,
           ` + model.VariantLabelSQL + ` AS variant_label,
           (SELECT url FROM product_images WHERE product_id = p.id ORDER BY sort_order LIMIT 1) AS image_url,
           COALESCE(t.on_hand, 0) AS on_hand, COALESCE(t.reserved, 0) AS reserved,
           COALESCE(t.on_hand, 0) - COALESCE(t.reserved, 0) AS available,
           round(COALESCE(t.value, 0), 2) AS value,
           CASE WHEN p.is_lot_tracked THEN (
               SELECT min(sb.expiry_date) FROM stock_balances b
               JOIN stock_batches sb ON sb.id = b.batch_id
               WHERE b.variant_id = v.id AND b.qty_on_hand > 0 %CELLS%) END AS nearest_expiry
    FROM product_variants v
    JOIN products p ON p.id = v.product_id
    JOIN units_of_measure u ON u.id = v.uom_id
    LEFT JOIN %TOTALS%
    %WHERE%
)`

// allScope is the stock_variant_totals scope that sums every warehouse.
const allScope = "00000000-0000-0000-0000-000000000000"

// levelSQL says which rows of s are on each level. Levels overlap (an item can
// be in stock and low), so they are not one column to compare.
var levelSQL = map[entity.StockLevel]string{
	entity.StockLevelIn:  "on_hand > 0",
	entity.StockLevelLow: "(available > 0 AND available <= min_stock)",
	entity.StockLevelOut: "available <= 0",
}

type stockRow struct {
	VariantID        string
	SKU              string `gorm:"column:sku"`
	Barcode          string
	VariantLabel     string
	IsActive         bool
	ProductID        string
	ProductName      string
	ProductStatus    string
	ImageURL         *string
	UnitCode         string
	OtherUnits       string
	Price            decimal.Decimal
	LastPurchaseCost *decimal.Decimal
	LotTracked       bool
	CostMethod       string
	MinStock         decimal.Decimal
	OnHand           decimal.Decimal
	Reserved         decimal.Decimal
	Value            decimal.Decimal
	NearestExpiry    *time.Time
}

func (r *Repository) Stock(ctx context.Context, f entity.StockFilter) (*entity.StockList, error) {
	with, args, scopes := stockWith, []any{}, []string{allScope}
	if ids, limited := branch.Listed(ctx); limited {
		// A branch has a total of its own, like a warehouse.
		scopes = ids
	}
	own := branch.Cond(ctx, "w.branch_id")
	if len(f.WarehouseIDs) > 0 {
		with = strings.Replace(with, "%CELLS%", "AND b.warehouse_id IN ? AND b.warehouse_id IN (SELECT w.id FROM warehouses w WHERE "+own+")", 1)
		args = append(args, f.WarehouseIDs)
		scopes = f.WarehouseIDs
	} else if own != "TRUE" {
		with = strings.Replace(with, "%CELLS%", "AND b.warehouse_id IN (SELECT w.id FROM warehouses w WHERE "+own+")", 1)
	} else {
		with = strings.Replace(with, "%CELLS%", "", 1)
	}
	if len(scopes) > 1 {
		with = strings.Replace(with, "%TOTALS%", `(SELECT variant_id, sum(on_hand) AS on_hand, sum(reserved) AS reserved, sum(value) AS value
        FROM stock_variant_totals WHERE scope_id IN ? %OWN% GROUP BY variant_id) t ON t.variant_id = v.id`, 1)
	} else {
		with = strings.Replace(with, "%TOTALS%", "stock_variant_totals t ON t.variant_id = v.id AND t.scope_id IN ? %OWN%", 1)
	}
	mine := ""
	if len(f.WarehouseIDs) > 0 && own != "TRUE" {
		mine = "AND scope_id IN (SELECT w.id FROM warehouses w WHERE " + own + ")"
	}
	with = strings.Replace(with, "%OWN%", mine, 1)
	args = append(args, scopes)
	var where []string
	if f.Search != "" {
		cond, a := matchVariant(f.Search)
		where = append(where, cond)
		args = append(args, a...)
	}
	if f.CategoryID != "" {
		where = append(where, "p.category_id = ?")
		args = append(args, f.CategoryID)
	}
	if len(where) > 0 {
		with = strings.Replace(with, "%WHERE%", "WHERE "+strings.Join(where, " AND "), 1)
	} else {
		with = strings.Replace(with, "%WHERE%", "", 1)
	}

	query, qargs := with+"\nSELECT * FROM s", append([]any{}, args...)
	var cond []string
	if len(f.Levels) > 0 {
		levels := make([]string, len(f.Levels))
		for i, l := range f.Levels {
			levels[i] = levelSQL[l]
		}
		cond = append(cond, "("+strings.Join(levels, " OR ")+")")
	}
	if f.Expiring {
		cond = append(cond, "nearest_expiry IS NOT NULL AND nearest_expiry <= (now() AT TIME ZONE 'Asia/Jakarta')::date + ?::int")
		qargs = append(qargs, entity.ExpiryWarningDays)
	}
	if len(cond) > 0 {
		query += "\nWHERE " + strings.Join(cond, " AND ")
	}
	switch f.Sort {
	case entity.StockSortAvailable:
		query += "\nORDER BY available, lower(product_name), product_id, sort_order, variant_id"
	case entity.StockSortValue:
		query += "\nORDER BY value DESC, lower(product_name), product_id, sort_order, variant_id"
	default:
		if f.Expiring {
			query += "\nORDER BY nearest_expiry, lower(product_name), product_id, sort_order, variant_id"
		} else {
			query += "\nORDER BY lower(product_name), product_id, sort_order, variant_id"
		}
	}
	query += "\nLIMIT ? OFFSET ?"
	qargs = append(qargs, f.Limit+1, (f.Page-1)*f.Limit)

	var rows []stockRow
	if err := r.db.WithContext(ctx).Raw(query, qargs...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.StockList{HasMore: len(rows) > f.Limit}
	if out.HasMore {
		rows = rows[:f.Limit]
	}
	out.Items = make([]entity.StockRow, len(rows))
	for i, x := range rows {
		out.Items[i] = entity.StockRow{VariantID: x.VariantID, SKU: x.SKU, Barcode: x.Barcode, VariantLabel: x.VariantLabel,
			IsActive: x.IsActive, ProductID: x.ProductID, ProductName: x.ProductName,
			ProductStatus: entity.ProductStatus(x.ProductStatus), ImageURL: x.ImageURL, UnitCode: x.UnitCode,
			OtherUnits: splitList(x.OtherUnits), Price: x.Price, LastPurchaseCost: x.LastPurchaseCost,
			LotTracked: x.LotTracked, CostMethod: entity.CostMethod(x.CostMethod), MinStock: x.MinStock,
			OnHand: x.OnHand, Reserved: x.Reserved, Value: x.Value, NearestExpiry: x.NearestExpiry}
	}
	return out, r.addBranches(ctx, out.Items, f.WarehouseIDs)
}

// addBranches splits the stock of these rows over the branches, from the
// totals kept per warehouse. The head office comes first.
func (r *Repository) addBranches(ctx context.Context, items []entity.StockRow, warehouseIDs []string) error {
	if len(items) == 0 {
		return nil
	}
	at := make(map[string]int, len(items))
	ids := make([]string, len(items))
	for i, x := range items {
		at[x.VariantID], ids[i] = i, x.VariantID
	}
	q := r.db.WithContext(ctx).Table("stock_variant_totals t").
		Select("t.variant_id, b.id AS branch_id, b.name AS branch, sum(t.on_hand) AS on_hand, sum(t.reserved) AS reserved").
		Joins("JOIN warehouses w ON w.id = t.scope_id").
		Joins("JOIN branches b ON b.id = w.branch_id").
		Where("t.variant_id IN ?", ids).
		Where(branch.Cond(ctx, "w.branch_id"))
	if len(warehouseIDs) > 0 {
		q = q.Where("w.id IN ?", warehouseIDs)
	}
	var rows []struct {
		VariantID string
		entity.StockAtBranch
	}
	if err := q.Group("t.variant_id, b.id").Having("sum(t.on_hand) <> 0 OR sum(t.reserved) <> 0").
		Order("b.is_hq DESC, lower(b.name), b.id").Scan(&rows).Error; err != nil {
		return err
	}
	for _, x := range rows {
		i := at[x.VariantID]
		items[i].Branches = append(items[i].Branches, x.StockAtBranch)
	}
	return nil
}

// --- Ledger -------------------------------------------------------------------------

func (r *Repository) Ledger(ctx context.Context, f entity.LedgerFilter) (*entity.Ledger, error) {
	q := r.db.WithContext(ctx).Table("stock_movements m").
		Select(`m.*, w.name AS warehouse_name, (SELECT br.name FROM branches br WHERE br.id = m.branch_id) AS branch, COALESCE(sb.batch_code, '') AS batch_code, u.code AS unit_code,
			COALESCE(a.name, '') AS user_name, v.sku, ` + model.VariantLabelSQL + ` AS variant_label,
			p.id AS product_id, p.name AS product_name`).
		Joins("JOIN product_variants v ON v.id = m.variant_id").
		Joins("JOIN products p ON p.id = v.product_id").
		Joins("JOIN warehouses w ON w.id = m.warehouse_id").
		Joins("JOIN units_of_measure u ON u.id = m.uom_id").
		Joins("LEFT JOIN stock_batches sb ON sb.id = m.batch_id").
		Joins("LEFT JOIN admins a ON a.id = m.user_id")
	q = branch.Where(ctx, q, "m.branch_id")
	if f.VariantID != "" {
		q = q.Where("m.variant_id = ?", f.VariantID)
	}
	if f.WarehouseID != "" {
		q = q.Where("m.warehouse_id = ?", f.WarehouseID)
	}
	if f.Type != "" {
		q = q.Where("m.movement_type = ?", f.Type)
	}
	if f.From != nil {
		q = q.Where("m.business_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("m.business_date <= ?", *f.To)
	}
	if f.Search != "" {
		cond, args := matchVariant(f.Search)
		pattern := "%" + escapeLike(f.Search) + "%"
		args = append(args, pattern, pattern)
		q = q.Where("("+cond+" OR m.reference_number ILIKE ? OR m.notes ILIKE ?)", args...)
	}
	var rows []model.LedgerRow
	if err := q.Order("m.occurred_at DESC, m.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.Ledger{HasMore: len(rows) > f.Limit}
	if out.HasMore {
		rows = rows[:f.Limit]
	}
	out.Items = make([]entity.LedgerRow, len(rows))
	for i := range rows {
		out.Items[i] = rows[i].ToEntity()
	}
	return out, nil
}

type batchRow struct {
	model.StockBatch
	WarehouseID   string
	WarehouseName string
	Branch        string
	OnHand        decimal.Decimal
	Reserved      decimal.Decimal
}

// Batches lists the batches of a variant that still hold stock, earliest expiry first.
func (r *Repository) Batches(ctx context.Context, variantID string) ([]entity.BatchRow, error) {
	var rows []batchRow
	if err := branch.Where(ctx, r.db.WithContext(ctx).Table("stock_balances b"), "w.branch_id").
		Select(`sb.*, b.warehouse_id, w.name AS warehouse_name, (SELECT br.name FROM branches br WHERE br.id = w.branch_id) AS branch,
			b.qty_on_hand AS on_hand, b.qty_reserved AS reserved`).
		Joins("JOIN stock_batches sb ON sb.id = b.batch_id").
		Joins("JOIN warehouses w ON w.id = b.warehouse_id").
		Where("b.variant_id = ? AND b.qty_on_hand > 0", variantID).
		Order("sb.expiry_date, sb.batch_code, w.name").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.BatchRow, len(rows))
	for i, x := range rows {
		out[i] = entity.BatchRow{Batch: *x.StockBatch.ToEntity(), WarehouseID: x.WarehouseID,
			WarehouseName: x.WarehouseName, Branch: x.Branch, OnHand: x.OnHand, Reserved: x.Reserved}
	}
	return out, nil
}

// --- Warehouses ---------------------------------------------------------------------

const warehouseSelect = `w.*, (SELECT br.name FROM branches br WHERE br.id = w.branch_id) AS branch,
	EXISTS (SELECT 1 FROM stock_balances b WHERE b.warehouse_id = w.id AND (b.qty_on_hand > 0 OR b.qty_reserved > 0)) AS has_stock,
	EXISTS (SELECT 1 FROM stock_movements m WHERE m.warehouse_id = w.id) AS has_movement`

func (r *Repository) Warehouses(ctx context.Context, all bool) ([]entity.Warehouse, error) {
	limit := branch.Where
	if all {
		limit = branch.Owned
	}
	var rows []model.Warehouse
	if err := limit(ctx, r.db.WithContext(ctx).Table("warehouses w").Select(warehouseSelect), "w.branch_id").
		Order("w.is_online DESC, w.is_active DESC, lower(w.name)").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.Warehouse, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
	}
	return out, nil
}

func (r *Repository) Warehouse(ctx context.Context, tx *gorm.DB, id string) (*entity.Warehouse, error) {
	return r.warehouse(ctx, tx, id, "UPDATE")
}

// UseWarehouse only shares the row: with FOR UPDATE two documents, or a
// document and an order whose stock rows refer to the warehouse, could wait
// for each other.
func (r *Repository) UseWarehouse(ctx context.Context, tx *gorm.DB, id string) (*entity.Warehouse, error) {
	return r.warehouse(ctx, tx, id, "SHARE")
}

func (r *Repository) warehouse(ctx context.Context, tx *gorm.DB, id, lock string) (*entity.Warehouse, error) {
	db := r.conn(ctx, tx)
	if tx != nil {
		// Lock the row first; the read below adds the derived flags.
		var locked model.Warehouse
		if err := db.Clauses(clause.Locking{Strength: lock}).Where("id = ?", id).Take(&locked).Error; err != nil {
			return nil, err
		}
	}
	var m model.Warehouse
	res := branch.Owned(ctx, db.Table("warehouses w").Select(warehouseSelect).Where("w.id = ?", id), "w.branch_id").Limit(1).Scan(&m)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	w := m.ToEntity()
	return &w, nil
}

func (r *Repository) WarehouseCodeTaken(ctx context.Context, tx *gorm.DB, code, exceptID string) (bool, error) {
	q := r.conn(ctx, tx).Model(&model.Warehouse{}).Where("upper(code) = upper(?)", code)
	if exceptID != "" {
		q = q.Where("id <> ?", exceptID)
	}
	var n int64
	err := q.Count(&n).Error
	return n > 0, err
}

func (r *Repository) CreateWarehouse(ctx context.Context, tx *gorm.DB, w *entity.Warehouse) error {
	now := clock.Now()
	return r.conn(ctx, tx).Create(&model.Warehouse{ID: w.ID, BranchID: w.BranchID, IsOnline: w.IsOnline, Code: w.Code, Name: w.Name, Address: w.Address,
		IsActive: w.IsActive, CreatedAt: now, UpdatedAt: now}).Error
}

func (r *Repository) UpdateWarehouse(ctx context.Context, tx *gorm.DB, w *entity.Warehouse) error {
	return r.conn(ctx, tx).Model(&model.Warehouse{}).Where("id = ?", w.ID).Updates(map[string]any{
		"branch_id": w.BranchID, "code": w.Code, "name": w.Name, "address": w.Address, "updated_at": clock.Now(),
	}).Error
}

func (r *Repository) SetWarehouseActive(ctx context.Context, tx *gorm.DB, id string, active bool) error {
	return r.conn(ctx, tx).Model(&model.Warehouse{}).Where("id = ?", id).
		Updates(map[string]any{"is_active": active, "updated_at": clock.Now()}).Error
}

func (r *Repository) SetOnlineWarehouse(ctx context.Context, tx *gorm.DB, id string) error {
	db := r.conn(ctx, tx)
	// Clear first: the partial unique index allows only one online warehouse in a branch.
	if err := db.Model(&model.Warehouse{}).
		Where("is_online AND id <> ? AND branch_id = (SELECT branch_id FROM warehouses WHERE id = ?)", id, id).
		Updates(map[string]any{"is_online": false, "updated_at": clock.Now()}).Error; err != nil {
		return err
	}
	return db.Model(&model.Warehouse{}).Where("id = ?", id).
		Updates(map[string]any{"is_online": true, "updated_at": clock.Now()}).Error
}

func (r *Repository) WarehouseReserved(ctx context.Context, tx *gorm.DB, id string) (bool, error) {
	var n int64
	err := r.conn(ctx, tx).Model(&model.StockBalance{}).Where("warehouse_id = ? AND qty_reserved > 0", id).
		Count(&n).Error
	return n > 0, err
}

// --- Units ----------------------------------------------------------------------------

const unitSelect = `u.*,
	(EXISTS (SELECT 1 FROM product_variants v WHERE v.uom_id = u.id)
	 OR EXISTS (SELECT 1 FROM product_variant_units vu WHERE vu.uom_id = u.id)) AS in_use`

func (r *Repository) Units(ctx context.Context) ([]entity.Unit, error) {
	var rows []model.Unit
	if err := r.db.WithContext(ctx).Table("units_of_measure u").Select(unitSelect).
		Order("u.is_active DESC, u.code").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.Unit, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
	}
	return out, nil
}

func (r *Repository) unit(ctx context.Context, tx *gorm.DB, where string, arg any) (*entity.Unit, error) {
	var m model.Unit
	res := r.conn(ctx, tx).Table("units_of_measure u").Select(unitSelect).Where(where, arg).Limit(1).Scan(&m)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	u := m.ToEntity()
	return &u, nil
}

func (r *Repository) Unit(ctx context.Context, tx *gorm.DB, id string) (*entity.Unit, error) {
	return r.unit(ctx, tx, "u.id = ?", id)
}

func (r *Repository) UnitByCode(ctx context.Context, tx *gorm.DB, code string) (*entity.Unit, error) {
	return r.unit(ctx, tx, "upper(u.code) = upper(?)", code)
}

func (r *Repository) UnitCodeTaken(ctx context.Context, tx *gorm.DB, code, exceptID string) (bool, error) {
	q := r.conn(ctx, tx).Model(&model.Unit{}).Where("upper(code) = upper(?)", code)
	if exceptID != "" {
		q = q.Where("id <> ?", exceptID)
	}
	var n int64
	err := q.Count(&n).Error
	return n > 0, err
}

func (r *Repository) CreateUnit(ctx context.Context, tx *gorm.DB, u *entity.Unit) error {
	now := clock.Now()
	return r.conn(ctx, tx).Create(&model.Unit{ID: u.ID, Code: u.Code, Name: u.Name, AllowDecimal: u.AllowDecimal,
		IsActive: u.IsActive, CreatedAt: now, UpdatedAt: now}).Error
}

func (r *Repository) UpdateUnit(ctx context.Context, tx *gorm.DB, u *entity.Unit) error {
	return r.conn(ctx, tx).Model(&model.Unit{}).Where("id = ?", u.ID).Updates(map[string]any{
		"code": u.Code, "name": u.Name, "allow_decimal": u.AllowDecimal, "is_active": u.IsActive,
		"updated_at": clock.Now(),
	}).Error
}
