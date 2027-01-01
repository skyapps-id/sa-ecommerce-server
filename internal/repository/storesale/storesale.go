// Package storesale stores sales made in a store and their returns (RFC 0029).
package storesale

import (
	"context"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

var _ repository.StoreSaleRepository = (*Repository)(nil)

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

func (r *Repository) List(ctx context.Context, f entity.StoreSaleFilter) (*entity.StoreSaleList, error) {
	q := branch.Where(ctx, r.db.WithContext(ctx).Table("store_sales d"), "d.branch_id").
		Select(`d.id, d.number, b.name AS branch, d.business_date, d.buyer_name, d.status, d.payment_method, d.total_amount,
			d.returned_amount, d.owed_amount, d.due_date, (SELECT count(*) FROM store_sale_lines l WHERE l.store_sale_id = d.id) AS lines,
			COALESCE(a.name, '') AS created_name, d.created_at`).
		Joins("JOIN branches b ON b.id = d.branch_id").
		Joins("LEFT JOIN admins a ON a.id = d.created_by")
	if len(f.Statuses) > 0 {
		q = q.Where("d.status IN ?", f.Statuses)
	}
	if len(f.Methods) > 0 {
		q = q.Where("d.payment_method IN ?", f.Methods)
	}
	if f.From != nil {
		q = q.Where("d.business_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("d.business_date <= ?", *f.To)
	}
	if f.CustomerID != "" {
		q = q.Where("d.customer_id = ?", f.CustomerID)
	}
	if f.Owing {
		q = q.Where("d.owed_amount > 0")
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where(`(d.number ILIKE ? OR d.buyer_name ILIKE ? OR d.buyer_phone ILIKE ? OR d.notes ILIKE ?
			OR EXISTS (SELECT 1 FROM store_sale_returns sr WHERE sr.store_sale_id = d.id AND sr.number ILIKE ?))`, p, p, p, p, p)
	}
	var rows []entity.StoreSaleSummary
	if err := q.Order("d.created_at DESC, d.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.StoreSaleList{Items: rows}
	if len(rows) > f.Limit {
		out.Items, out.HasMore = rows[:f.Limit], true
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type names struct {
	Branch, Warehouse, CashAccount      string
	CreatedName, PostedName, VoidedName string
	Points                              int
}

func (r *Repository) Get(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StoreSale, error) {
	db := r.conn(ctx, tx)
	q := branch.Owned(ctx, db, "branch_id")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var m model.StoreSale
	if err := q.Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	var n names
	if err := db.Table("store_sales d").
		Select(`b.name AS branch, w.name AS warehouse, COALESCE(c.name, '') AS cash_account, COALESCE(ca.name, '') AS created_name,
			COALESCE(pa.name, '') AS posted_name, COALESCE(va.name, '') AS voided_name,
			(SELECT COALESCE(sum(points), 0) FROM point_entries WHERE store_sale_id = d.id) AS points`).
		Joins("JOIN branches b ON b.id = d.branch_id").
		Joins("JOIN warehouses w ON w.id = d.warehouse_id").
		Joins("LEFT JOIN cash_accounts c ON c.id = d.cash_account_id").
		Joins("LEFT JOIN admins ca ON ca.id = d.created_by").
		Joins("LEFT JOIN admins pa ON pa.id = d.posted_by").
		Joins("LEFT JOIN admins va ON va.id = d.voided_by").
		Where("d.id = ?", id).Scan(&n).Error; err != nil {
		return nil, err
	}
	var lines []struct {
		model.StoreSaleLine
		model.DocLineRow
	}
	if err := db.Table("store_sale_lines l").
		Select(`l.*, l.id AS line_id, p.id AS product_id, p.name AS product_name, v.sku, `+model.VariantLabelSQL+` AS variant_label,
			u.code AS unit_code, p.is_lot_tracked AS lot_tracked`).
		Joins("JOIN product_variants v ON v.id = l.variant_id").
		Joins("JOIN products p ON p.id = v.product_id").
		Joins("JOIN units_of_measure u ON u.id = l.uom_id").
		Where("l.store_sale_id = ?", id).Order("l.line_number").Scan(&lines).Error; err != nil {
		return nil, err
	}
	s := &entity.StoreSale{ID: m.ID, Number: m.Number, BranchID: m.BranchID, Branch: n.Branch, WarehouseID: m.WarehouseID,
		Warehouse: n.Warehouse, BusinessDate: m.BusinessDate, SoldAt: m.SoldAt, Status: entity.StoreSaleStatus(m.Status),
		CustomerID: m.CustomerID, DueDate: m.DueDate, DownAmount: m.DownAmount, OwedAmount: m.OwedAmount, BuyerName: m.BuyerName, BuyerPhone: m.BuyerPhone, DiscountKind: entity.DiscountKind(m.DiscountKind),
		DiscountValue: m.DiscountValue, GoodsAmount: m.GoodsAmount, DiscountAmount: m.DiscountAmount, TotalAmount: m.TotalAmount,
		CogsAmount: m.CogsAmount, ReturnedAmount: m.ReturnedAmount, PaymentMethod: entity.StorePayment(m.PaymentMethod),
		CashAccountID: deref(m.CashAccountID), CashAccount: n.CashAccount, ReceivedAmount: m.ReceivedAmount, Notes: m.Notes,
		CreatedBy: m.CreatedBy, CreatedName: n.CreatedName, PostedBy: m.PostedBy, PostedName: n.PostedName, PostedAt: m.PostedAt,
		VoidedBy: m.VoidedBy, VoidedName: n.VoidedName, VoidedAt: m.VoidedAt, VoidReason: m.VoidReason, CreatedAt: m.CreatedAt, Points: n.Points,
		Lines: make([]entity.StoreSaleLine, len(lines))}
	for i := range lines {
		l := &lines[i]
		s.Lines[i] = entity.StoreSaleLine{ID: l.ID, LineNumber: l.LineNumber, VariantID: l.VariantID, UnitID: l.UomID, Factor: l.Factor,
			Qty: l.Qty, UnitPrice: l.UnitPrice, DiscountKind: entity.DiscountKind(l.DiscountKind), DiscountValue: l.DiscountValue,
			NetAmount: l.NetAmount, LineAmount: l.LineAmount, CogsAmount: l.CogsAmount, ReturnedQty: l.ReturnedQty,
			ReturnedAmount: l.ReturnedAmount, Item: l.ToEntity()}
	}
	var err error
	if s.Returns, err = r.returns(db, id); err != nil || m.PaymentMethod != string(entity.StorePayCredit) {
		return s, err
	}
	err = db.Table("receivable_allocations x").
		Select("p.id, p.number, p.business_date, p.method, c.name AS cash_account, x.amount").
		Joins("JOIN receivable_payments p ON p.id = x.receivable_payment_id AND p.status = 'posted'").
		Joins("JOIN cash_accounts c ON c.id = p.cash_account_id").
		Where("x.store_sale_id = ?", id).Order("p.business_date, p.created_at, p.id").Scan(&s.Payments).Error
	return s, err
}

func (r *Repository) returns(db *gorm.DB, saleID string) ([]entity.StoreSaleReturn, error) {
	var rows []struct {
		model.StoreSaleReturn
		CashAccount string
		CreatedName string
	}
	if err := db.Table("store_sale_returns r").
		Select("r.*, COALESCE(c.name, '') AS cash_account, COALESCE(a.name, '') AS created_name").
		Joins("LEFT JOIN cash_accounts c ON c.id = r.cash_account_id").
		Joins("LEFT JOIN admins a ON a.id = r.created_by").
		Where("r.store_sale_id = ?", saleID).Order("r.created_at, r.id").Scan(&rows).Error; err != nil || len(rows) == 0 {
		return nil, err
	}
	out, at := make([]entity.StoreSaleReturn, len(rows)), make(map[string]int, len(rows))
	ids := make([]string, len(rows))
	for i := range rows {
		m := &rows[i]
		ids[i], at[m.ID] = m.ID, i
		out[i] = entity.StoreSaleReturn{ID: m.ID, ClientID: m.ClientID, Number: m.Number, StoreSaleID: m.StoreSaleID,
			WarehouseID: m.WarehouseID, BusinessDate: m.BusinessDate, CashAccountID: deref(m.CashAccountID), CashAccount: m.CashAccount,
			TotalAmount: m.TotalAmount, DebtAmount: m.DebtAmount, CogsAmount: m.CogsAmount, WrittenOffAmount: m.WrittenOffAmount, Reason: m.Reason,
			CreatedBy: m.CreatedBy, CreatedName: m.CreatedName, CreatedAt: m.CreatedAt}
	}
	var lines []model.StoreSaleReturnLine
	if err := db.Where("store_sale_return_id IN ?", ids).Order("line_number").Find(&lines).Error; err != nil {
		return nil, err
	}
	for _, l := range lines {
		ret := &out[at[l.StoreSaleReturnID]]
		ret.Lines = append(ret.Lines, entity.StoreSaleReturnLine{ID: l.ID, LineNumber: l.LineNumber, SaleLineID: l.StoreSaleLineID,
			Qty: l.Qty, Restock: l.Restock, LineAmount: l.LineAmount, CogsAmount: l.CogsAmount})
	}
	return out, nil
}

func fields(s *entity.StoreSale) map[string]any {
	return map[string]any{
		"warehouse_id": s.WarehouseID, "business_date": s.BusinessDate, "buyer_name": s.BuyerName, "buyer_phone": s.BuyerPhone,
		"discount_kind": string(s.DiscountKind), "discount_value": s.DiscountValue, "goods_amount": s.GoodsAmount,
		"discount_amount": s.DiscountAmount, "total_amount": s.TotalAmount, "payment_method": string(s.PaymentMethod),
		"cash_account_id": nullable(s.CashAccountID), "customer_id": s.CustomerID, "due_date": s.DueDate, "down_amount": s.DownAmount,
		"received_amount": s.ReceivedAmount, "notes": s.Notes, "updated_at": clock.Now(),
	}
}

func replaceLines(db *gorm.DB, s *entity.StoreSale) error {
	if err := db.Where("store_sale_id = ?", s.ID).Delete(&model.StoreSaleLine{}).Error; err != nil {
		return err
	}
	lines := make([]model.StoreSaleLine, len(s.Lines))
	for i, l := range s.Lines {
		lines[i] = model.StoreSaleLine{ID: l.ID, StoreSaleID: s.ID, LineNumber: l.LineNumber, VariantID: l.VariantID, UomID: l.UnitID,
			Factor: l.Factor, Qty: l.Qty, UnitPrice: l.UnitPrice, DiscountKind: string(l.DiscountKind), DiscountValue: l.DiscountValue,
			NetAmount: l.NetAmount, LineAmount: l.LineAmount, CogsAmount: l.CogsAmount}
	}
	return db.Create(&lines).Error
}

func (r *Repository) Save(ctx context.Context, tx *gorm.DB, s *entity.StoreSale, create bool) error {
	db := tx.WithContext(ctx)
	if create {
		now := clock.Now()
		if err := db.Create(&model.StoreSale{ID: s.ID, WarehouseID: s.WarehouseID, BusinessDate: s.BusinessDate,
			Status: string(entity.StoreSaleDraft), DiscountKind: string(s.DiscountKind), PaymentMethod: string(s.PaymentMethod),
			CashAccountID: nullable(s.CashAccountID), CustomerID: s.CustomerID, DueDate: s.DueDate, DownAmount: s.DownAmount, CreatedBy: s.CreatedBy, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
			return err
		}
	}
	if err := db.Model(&model.StoreSale{}).Where("id = ?", s.ID).Updates(fields(s)).Error; err != nil {
		return err
	}
	return replaceLines(db, s)
}

func (r *Repository) SetPosted(ctx context.Context, tx *gorm.DB, s *entity.StoreSale) error {
	db := tx.WithContext(ctx)
	f := fields(s)
	f["number"], f["status"], f["sold_at"], f["cogs_amount"] = s.Number, string(s.Status), s.SoldAt, s.CogsAmount
	f["owed_amount"] = s.OwedAmount
	f["posted_by"], f["posted_at"] = s.PostedBy, s.PostedAt
	if err := db.Model(&model.StoreSale{}).Where("id = ?", s.ID).Updates(f).Error; err != nil {
		return err
	}
	return replaceLines(db, s)
}

func (r *Repository) SetStatus(ctx context.Context, tx *gorm.DB, s *entity.StoreSale) error {
	return tx.WithContext(ctx).Model(&model.StoreSale{}).Where("id = ?", s.ID).Updates(map[string]any{
		"status": string(s.Status), "voided_by": s.VoidedBy, "voided_at": s.VoidedAt, "void_reason": s.VoidReason,
		"owed_amount": s.OwedAmount, "updated_at": clock.Now(),
	}).Error
}

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Where("id = ?", id).Delete(&model.StoreSale{}).Error
}

func (r *Repository) CreateReturn(ctx context.Context, tx *gorm.DB, ret *entity.StoreSaleReturn) error {
	db := tx.WithContext(ctx)
	if err := db.Create(&model.StoreSaleReturn{ID: ret.ID, ClientID: ret.ClientID, Number: ret.Number, StoreSaleID: ret.StoreSaleID,
		WarehouseID: ret.WarehouseID, BusinessDate: ret.BusinessDate, CashAccountID: nullable(ret.CashAccountID), TotalAmount: ret.TotalAmount,
		DebtAmount: ret.DebtAmount,
		CogsAmount: ret.CogsAmount, WrittenOffAmount: ret.WrittenOffAmount, Reason: ret.Reason, CreatedBy: ret.CreatedBy,
		CreatedAt: ret.CreatedAt}).Error; err != nil {
		return err
	}
	lines := make([]model.StoreSaleReturnLine, len(ret.Lines))
	for i, l := range ret.Lines {
		lines[i] = model.StoreSaleReturnLine{ID: l.ID, StoreSaleReturnID: ret.ID, StoreSaleLineID: l.SaleLineID, LineNumber: l.LineNumber,
			Qty: l.Qty, Restock: l.Restock, LineAmount: l.LineAmount, CogsAmount: l.CogsAmount}
	}
	if err := db.Create(&lines).Error; err != nil {
		return err
	}
	for _, l := range ret.Lines {
		if err := db.Model(&model.StoreSaleLine{}).Where("id = ?", l.SaleLineID).Updates(map[string]any{
			"returned_qty":    gorm.Expr("returned_qty + ?", l.Qty),
			"returned_amount": gorm.Expr("returned_amount + ?", l.LineAmount),
		}).Error; err != nil {
			return err
		}
	}
	return db.Model(&model.StoreSale{}).Where("id = ?", ret.StoreSaleID).Updates(map[string]any{
		"returned_amount": gorm.Expr("returned_amount + ?", ret.TotalAmount),
		"owed_amount":     gorm.Expr("owed_amount - ?", ret.DebtAmount), "updated_at": clock.Now(),
	}).Error
}

func (r *Repository) Worth(ctx context.Context, tx *gorm.DB, id string) (string, decimal.Decimal, error) {
	var x struct {
		CustomerID *string
		Worth      decimal.Decimal
	}
	err := tx.WithContext(ctx).Raw(`
SELECT customer_id, CASE WHEN status = 'posted' AND owed_amount = 0 THEN total_amount - returned_amount ELSE 0 END AS worth
FROM store_sales WHERE id = ?`, id).Scan(&x).Error
	return deref(x.CustomerID), x.Worth, err
}

func (r *Repository) Units(ctx context.Context, variantIDs []string) (map[string][]entity.VariantUnit, error) {
	var rows []struct {
		VariantID    string
		UnitID       string
		UnitCode     string
		UnitName     string
		AllowDecimal bool
		Factor       decimal.Decimal
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT x.variant_id, x.uom_id AS unit_id, u.code AS unit_code, u.name AS unit_name, u.allow_decimal, x.factor
FROM (SELECT id AS variant_id, uom_id, 1::numeric AS factor, true AS base FROM product_variants WHERE id IN @ids
      UNION ALL
      SELECT variant_id, uom_id, factor, false FROM product_variant_units WHERE variant_id IN @ids) x
JOIN units_of_measure u ON u.id = x.uom_id
ORDER BY x.variant_id, x.base DESC, x.factor, u.code`, map[string]any{"ids": variantIDs}).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string][]entity.VariantUnit, len(variantIDs))
	for _, x := range rows {
		out[x.VariantID] = append(out[x.VariantID], entity.VariantUnit{UnitID: x.UnitID, UnitCode: x.UnitCode, UnitName: x.UnitName,
			AllowDecimal: x.AllowDecimal, Factor: x.Factor})
	}
	return out, nil
}
