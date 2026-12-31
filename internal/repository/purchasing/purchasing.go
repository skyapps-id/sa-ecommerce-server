// Package purchasing stores suppliers, purchases, supplier payments and
// purchase returns (RFC 0011).
package purchasing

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

var _ repository.PurchasingRepository = (*Repository)(nil)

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

func lockQ(q *gorm.DB, lock bool) *gorm.DB {
	if lock {
		return q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return q
}

// debtSQL is what a supplier is still owed on posted purchases, of the branches
// the admin reaches.
func debtSQL(ctx context.Context) string {
	return `COALESCE((SELECT sum(p.total_amount - p.paid_amount) FROM purchases p
    WHERE p.supplier_id = s.id AND p.status = 'posted' AND ` + branch.OwnedCond(ctx, "p.branch_id") + `), 0)`
}

// --- Suppliers ------------------------------------------------------------------

type supplierRow struct {
	model.Supplier
	Debt decimal.Decimal
}

func (s *supplierRow) toEntity() entity.Supplier {
	return entity.Supplier{ID: s.ID, Code: s.Code, Name: s.Name, ContactName: s.ContactName, Phone: s.Phone,
		Email: s.Email, Address: s.Address, TaxID: s.TaxID, PaymentTermDays: s.PaymentTermDays, BankName: s.BankName,
		BankAccountNo: s.BankAccountNo, BankAccountName: s.BankAccountName, Notes: s.Notes, IsActive: s.IsActive,
		Debt: s.Debt, CreatedAt: s.CreatedAt}
}

func (r *Repository) ListSuppliers(ctx context.Context, f entity.SupplierFilter) (*entity.SupplierList, error) {
	q := r.db.WithContext(ctx).Table("suppliers s").Select("s.*, " + debtSQL(ctx) + " AS debt")
	if f.Active != nil {
		q = q.Where("s.is_active = ?", *f.Active)
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where("(s.name ILIKE ? OR s.code ILIKE ? OR s.phone ILIKE ? OR s.contact_name ILIKE ?)", p, p, p, p)
	}
	var rows []supplierRow
	if err := q.Order("s.is_active DESC, lower(s.name), s.id").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.SupplierList{Items: make([]entity.Supplier, 0, len(rows))}
	for i := range rows {
		if i == f.Limit {
			out.HasMore = true
			break
		}
		out.Items = append(out.Items, rows[i].toEntity())
	}
	return out, nil
}

func (r *Repository) GetSupplier(ctx context.Context, tx *gorm.DB, id string) (*entity.Supplier, error) {
	var row supplierRow
	res := r.conn(ctx, tx).Table("suppliers s").Select("s.*, "+debtSQL(ctx)+" AS debt").Where("s.id = ?", id).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	s := row.toEntity()
	return &s, nil
}

func (r *Repository) SupplierByCode(ctx context.Context, tx *gorm.DB, code string) (*entity.Supplier, error) {
	var row supplierRow
	if err := r.conn(ctx, tx).Model(&model.Supplier{}).Where("upper(code) = upper(?)", code).Take(&row.Supplier).Error; err != nil {
		return nil, err
	}
	s := row.toEntity()
	return &s, nil
}

func (r *Repository) SupplierNameTaken(ctx context.Context, tx *gorm.DB, name string) (bool, error) {
	var taken bool
	err := r.conn(ctx, tx).Raw(`SELECT EXISTS (SELECT 1 FROM suppliers WHERE lower(name) = lower(?))`, name).Scan(&taken).Error
	return taken, err
}

func supplierModel(s *entity.Supplier) model.Supplier {
	return model.Supplier{ID: s.ID, Code: s.Code, Name: s.Name, ContactName: s.ContactName, Phone: s.Phone,
		Email: s.Email, Address: s.Address, TaxID: s.TaxID, PaymentTermDays: s.PaymentTermDays, BankName: s.BankName,
		BankAccountNo: s.BankAccountNo, BankAccountName: s.BankAccountName, Notes: s.Notes, IsActive: s.IsActive}
}

func (r *Repository) CreateSupplier(ctx context.Context, tx *gorm.DB, s *entity.Supplier) error {
	m := supplierModel(s)
	m.CreatedAt, m.UpdatedAt = clock.Now(), clock.Now()
	return r.conn(ctx, tx).Create(&m).Error
}

func (r *Repository) UpdateSupplier(ctx context.Context, tx *gorm.DB, s *entity.Supplier) error {
	return r.conn(ctx, tx).Model(&model.Supplier{}).Where("id = ?", s.ID).Updates(map[string]any{
		"code": s.Code, "name": s.Name, "contact_name": s.ContactName, "phone": s.Phone, "email": s.Email,
		"address": s.Address, "tax_id": s.TaxID, "payment_term_days": s.PaymentTermDays, "bank_name": s.BankName,
		"bank_account_no": s.BankAccountNo, "bank_account_name": s.BankAccountName, "notes": s.Notes,
		"updated_at": clock.Now(),
	}).Error
}

func (r *Repository) SetSupplierActive(ctx context.Context, tx *gorm.DB, id string, active bool) error {
	return r.conn(ctx, tx).Model(&model.Supplier{}).Where("id = ?", id).
		Updates(map[string]any{"is_active": active, "updated_at": clock.Now()}).Error
}

func (r *Repository) DeleteSupplier(ctx context.Context, tx *gorm.DB, id string) error {
	return r.conn(ctx, tx).Where("id = ?", id).Delete(&model.Supplier{}).Error
}

func (r *Repository) SupplierUsed(ctx context.Context, tx *gorm.DB, id string) (bool, error) {
	var used bool
	err := r.conn(ctx, tx).Raw(`SELECT EXISTS (SELECT 1 FROM purchases WHERE supplier_id = ?)
        OR EXISTS (SELECT 1 FROM supplier_payments WHERE supplier_id = ?)
        OR EXISTS (SELECT 1 FROM purchase_returns WHERE supplier_id = ?)`, id, id, id).Scan(&used).Error
	return used, err
}

// --- Purchases ------------------------------------------------------------------

// payStatusSQL is entity.PayStatusOf as conditions: it is derived, not a column.
var payStatusSQL = map[entity.PayStatus]string{
	entity.PayUnpaid:  "(d.paid_amount = 0 AND d.total_amount > 0)",
	entity.PayPartial: "(d.paid_amount > 0 AND d.paid_amount < d.total_amount)",
	entity.PayPaid:    "(d.paid_amount >= d.total_amount)",
}

func (r *Repository) ListPurchases(ctx context.Context, f entity.PurchaseFilter) (*entity.PurchaseList, error) {
	q := r.db.WithContext(ctx).Table("purchases d").
		Select(`d.id, d.number, COALESCE(s.name, '') AS supplier, d.supplier_invoice_no, w.name AS warehouse,
			(SELECT br.name FROM branches br WHERE br.id = d.branch_id) AS branch,
			d.business_date, d.status, d.payment_type, d.total_amount, d.paid_amount, d.due_date, d.created_at,
			(SELECT count(*) FROM purchase_lines l WHERE l.purchase_id = d.id) AS lines`).
		Joins("JOIN warehouses w ON w.id = d.warehouse_id").
		Joins("LEFT JOIN suppliers s ON s.id = d.supplier_id")
	q = branch.Where(ctx, q, "d.branch_id")
	if len(f.Statuses) > 0 {
		q = q.Where("d.status IN ?", f.Statuses)
	}
	if f.SupplierID != "" {
		q = q.Where("d.supplier_id = ?", f.SupplierID)
	}
	if len(f.PayStatuses) > 0 {
		pay := make([]string, len(f.PayStatuses))
		for i, s := range f.PayStatuses {
			pay[i] = payStatusSQL[s]
		}
		q = q.Where("d.status = 'posted' AND (" + strings.Join(pay, " OR ") + ")")
	}
	if f.Open {
		q = q.Where("d.status = 'posted' AND d.paid_amount < d.total_amount")
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where("(d.number ILIKE ? OR d.supplier_invoice_no ILIKE ? OR s.name ILIKE ? OR d.notes ILIKE ?)", p, p, p, p)
	}
	order := "d.created_at DESC, d.id DESC"
	if f.Open {
		order = "d.due_date NULLS LAST, d.business_date, d.id"
	}
	var rows []entity.PurchaseSummary
	if err := q.Order(order).Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.PurchaseList{Items: rows}
	if len(rows) > f.Limit {
		out.Items, out.HasMore = rows[:f.Limit], true
	}
	if out.Items == nil {
		out.Items = []entity.PurchaseSummary{}
	}
	return out, nil
}

type purchaseNames struct {
	Supplier    string
	Warehouse   string
	CashAccount string
	CreatedName string
	PostedName  string
	VoidedName  string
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

func (r *Repository) GetPurchase(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.Purchase, error) {
	db := r.conn(ctx, tx)
	var m model.Purchase
	if err := branch.Owned(ctx, lockQ(db, lock), "branch_id").Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	var n purchaseNames
	if err := db.Table("purchases d").
		Select(`COALESCE(s.name, '') AS supplier, w.name AS warehouse, COALESCE(c.name, '') AS cash_account,
			COALESCE(ca.name, '') AS created_name, COALESCE(pa.name, '') AS posted_name, COALESCE(va.name, '') AS voided_name`).
		Joins("JOIN warehouses w ON w.id = d.warehouse_id").
		Joins("LEFT JOIN suppliers s ON s.id = d.supplier_id").
		Joins("LEFT JOIN cash_accounts c ON c.id = d.cash_account_id").
		Joins("LEFT JOIN admins ca ON ca.id = d.created_by").
		Joins("LEFT JOIN admins pa ON pa.id = d.posted_by").
		Joins("LEFT JOIN admins va ON va.id = d.voided_by").
		Where("d.id = ?", id).Scan(&n).Error; err != nil {
		return nil, err
	}
	var lines []model.PurchaseLine
	if err := db.Where("purchase_id = ?", id).Order("line_number").Find(&lines).Error; err != nil {
		return nil, err
	}
	its, err := items(db, "purchase_lines", "purchase_id", id)
	if err != nil {
		return nil, err
	}
	p := &entity.Purchase{ID: m.ID, BranchID: m.BranchID, Number: m.Number, SupplierID: m.SupplierID, Supplier: n.Supplier,
		SupplierInvoiceNo: m.SupplierInvoiceNo, WarehouseID: m.WarehouseID, Warehouse: n.Warehouse,
		BusinessDate: m.BusinessDate, Status: entity.PurchaseStatus(m.Status),
		DiscountKind: entity.DiscountKind(m.DiscountKind), DiscountValue: m.DiscountValue,
		ShippingAmount: m.ShippingAmount, TaxMode: entity.TaxMode(m.TaxMode), TaxEnabled: m.TaxEnabled,
		TaxInvoiceAmount: m.TaxInvoiceAmount, TaxAdjustment: m.TaxAdjustment, SubtotalAmount: m.SubtotalAmount,
		DiscountAmount: m.DiscountAmount, TaxAmount: m.TaxAmount, TotalAmount: m.TotalAmount,
		PaymentType: entity.PaymentType(m.PaymentType), CashAccountID: m.CashAccountID, CashAccount: n.CashAccount,
		DueDate: m.DueDate, PaidAmount: m.PaidAmount, Notes: m.Notes, CreatedBy: m.CreatedBy,
		CreatedName: n.CreatedName, PostedBy: m.PostedBy, PostedName: n.PostedName, PostedAt: m.PostedAt,
		VoidedBy: m.VoidedBy, VoidedName: n.VoidedName, VoidedAt: m.VoidedAt, VoidReason: m.VoidReason,
		CreatedAt: m.CreatedAt, Lines: make([]entity.PurchaseLine, len(lines))}
	for i, l := range lines {
		p.Lines[i] = entity.PurchaseLine{ID: l.ID, LineNumber: l.LineNumber, VariantID: l.VariantID, UnitID: l.UomID,
			Factor: l.Factor, Qty: l.Qty, BonusQty: l.BonusQty, UnitPrice: l.UnitPrice,
			DiscountKind: entity.DiscountKind(l.DiscountKind), DiscountValue: l.DiscountValue, TaxRate: l.TaxRate,
			BatchCode: l.BatchCode, ExpiryDate: l.ExpiryDate, BatchID: l.BatchID, LineAmount: l.LineAmount,
			TaxAmount: l.TaxAmount, ShippingAmount: l.ShippingAmount, UnitCostBase: l.UnitCostBase, Item: its[l.ID]}
		if p.Lines[i].Item.BatchCode == "" {
			p.Lines[i].Item.BatchCode = l.BatchCode
			p.Lines[i].Item.ExpiryDate = l.ExpiryDate
		}
	}
	var pays []entity.PaymentAllocationRow
	if err := db.Table("supplier_payment_allocations a").
		Select("sp.id AS payment_id, sp.number, sp.business_date, sp.method, a.amount, sp.status").
		Joins("JOIN supplier_payments sp ON sp.id = a.supplier_payment_id").
		Where("a.purchase_id = ?", id).Order("sp.created_at, sp.id").Scan(&pays).Error; err != nil {
		return nil, err
	}
	p.Payments = pays
	return p, nil
}

func purchaseLineModels(p *entity.Purchase) []model.PurchaseLine {
	lines := make([]model.PurchaseLine, len(p.Lines))
	for i, l := range p.Lines {
		lines[i] = model.PurchaseLine{ID: l.ID, PurchaseID: p.ID, LineNumber: l.LineNumber, VariantID: l.VariantID,
			UomID: l.UnitID, Factor: l.Factor, Qty: l.Qty, BonusQty: l.BonusQty, UnitPrice: l.UnitPrice,
			DiscountKind: string(l.DiscountKind), DiscountValue: l.DiscountValue, TaxRate: l.TaxRate,
			LineAmount: l.LineAmount, TaxAmount: l.TaxAmount, ShippingAmount: l.ShippingAmount, BatchCode: l.BatchCode,
			ExpiryDate: l.ExpiryDate, BatchID: l.BatchID, UnitCostBase: l.UnitCostBase}
	}
	return lines
}

func purchaseFields(p *entity.Purchase) map[string]any {
	return map[string]any{
		"supplier_id": p.SupplierID, "supplier_invoice_no": p.SupplierInvoiceNo, "warehouse_id": p.WarehouseID,
		"business_date": p.BusinessDate, "discount_kind": string(p.DiscountKind), "discount_value": p.DiscountValue,
		"shipping_amount": p.ShippingAmount, "tax_mode": string(p.TaxMode), "tax_enabled": p.TaxEnabled,
		"tax_invoice_amount": p.TaxInvoiceAmount, "tax_adjustment": p.TaxAdjustment,
		"subtotal_amount": p.SubtotalAmount, "discount_amount": p.DiscountAmount, "tax_amount": p.TaxAmount,
		"total_amount": p.TotalAmount, "payment_type": string(p.PaymentType), "cash_account_id": p.CashAccountID,
		"due_date": p.DueDate, "notes": p.Notes, "updated_at": clock.Now(),
	}
}

func (r *Repository) replaceLines(db *gorm.DB, p *entity.Purchase) error {
	if err := db.Where("purchase_id = ?", p.ID).Delete(&model.PurchaseLine{}).Error; err != nil {
		return err
	}
	lines := purchaseLineModels(p)
	if len(lines) == 0 {
		return nil
	}
	return db.Create(&lines).Error
}

func (r *Repository) SavePurchase(ctx context.Context, tx *gorm.DB, p *entity.Purchase, create bool) error {
	db := tx.WithContext(ctx)
	if create {
		now := clock.Now()
		if err := db.Create(&model.Purchase{ID: p.ID, SupplierID: p.SupplierID, WarehouseID: p.WarehouseID,
			BusinessDate: p.BusinessDate, Status: string(entity.PurchaseDraft), DiscountKind: string(p.DiscountKind),
			TaxMode: string(p.TaxMode), PaymentType: string(p.PaymentType), CashAccountID: p.CashAccountID,
			CreatedBy: p.CreatedBy, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
			return err
		}
	}
	if err := db.Model(&model.Purchase{}).Where("id = ?", p.ID).Updates(purchaseFields(p)).Error; err != nil {
		return err
	}
	return r.replaceLines(db, p)
}

func (r *Repository) SetPurchasePosted(ctx context.Context, tx *gorm.DB, p *entity.Purchase) error {
	db := tx.WithContext(ctx)
	f := purchaseFields(p)
	f["number"], f["status"], f["posted_by"], f["posted_at"], f["paid_amount"] =
		p.Number, string(p.Status), p.PostedBy, p.PostedAt, p.PaidAmount
	if err := db.Model(&model.Purchase{}).Where("id = ?", p.ID).Updates(f).Error; err != nil {
		return err
	}
	return r.replaceLines(db, p)
}

func (r *Repository) SetPurchaseStatus(ctx context.Context, tx *gorm.DB, p *entity.Purchase) error {
	return tx.WithContext(ctx).Model(&model.Purchase{}).Where("id = ?", p.ID).Updates(map[string]any{
		"status": string(p.Status), "voided_by": p.VoidedBy, "voided_at": p.VoidedAt, "void_reason": p.VoidReason,
		"paid_amount": p.PaidAmount, "updated_at": clock.Now(),
	}).Error
}

func (r *Repository) DeletePurchase(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Where("id = ?", id).Delete(&model.Purchase{}).Error
}

func (r *Repository) InvoiceNoUsed(ctx context.Context, tx *gorm.DB, supplierID, invoiceNo, exceptID string) ([]string, error) {
	var nums []string
	err := r.conn(ctx, tx).Table("purchases").
		Select("COALESCE(number, 'draft')").
		Where("supplier_id = ? AND lower(supplier_invoice_no) = lower(?) AND id::text <> ? AND status IN ('draft','posted')",
			supplierID, invoiceNo, exceptID).
		Order("created_at").Scan(&nums).Error
	return nums, err
}

func (r *Repository) LockOpenPurchases(ctx context.Context, tx *gorm.DB, supplierID string) ([]entity.Purchase, error) {
	var rows []model.Purchase
	if err := branch.Owned(ctx, tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}), "branch_id").
		Where("supplier_id = ? AND status = 'posted' AND paid_amount < total_amount", supplierID).
		Order("due_date NULLS LAST, business_date, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.Purchase, len(rows))
	for i, m := range rows {
		out[i] = entity.Purchase{ID: m.ID, BranchID: m.BranchID, Number: m.Number, SupplierID: m.SupplierID, BusinessDate: m.BusinessDate,
			Status: entity.PurchaseStatus(m.Status), TotalAmount: m.TotalAmount, PaidAmount: m.PaidAmount,
			DueDate: m.DueDate, PaymentType: entity.PaymentType(m.PaymentType)}
	}
	return out, nil
}

func (r *Repository) AddPaid(ctx context.Context, tx *gorm.DB, purchaseID string, amount decimal.Decimal) error {
	return tx.WithContext(ctx).Model(&model.Purchase{}).Where("id = ?", purchaseID).Updates(map[string]any{
		"paid_amount": gorm.Expr("paid_amount + ?", amount), "updated_at": clock.Now(),
	}).Error
}

func (r *Repository) SetLastPurchase(ctx context.Context, tx *gorm.DB, variantID string, cost decimal.Decimal, day time.Time) (*decimal.Decimal, error) {
	var prev struct{ LastPurchaseCost *decimal.Decimal }
	db := tx.WithContext(ctx)
	if err := db.Table("product_variants").Select("last_purchase_cost").Where("id = ?", variantID).
		Scan(&prev).Error; err != nil {
		return nil, err
	}
	// A purchase dated before the last one does not replace a newer price.
	err := db.Exec(`UPDATE product_variants SET last_purchase_cost = ?, last_purchase_at = ?
        WHERE id = ? AND (last_purchase_at IS NULL OR last_purchase_at <= ?)`, cost, day, variantID, day).Error
	return prev.LastPurchaseCost, err
}

type priceRow struct {
	VariantID    string
	ProductID    string
	ProductName  string
	SKU          string `gorm:"column:sku"`
	VariantLabel string
	Price        decimal.Decimal
}

func (r *Repository) VariantPrices(ctx context.Context, tx *gorm.DB, ids []string) (map[string]entity.PriceAlert, error) {
	var rows []priceRow
	if err := r.conn(ctx, tx).Table("product_variants v").
		Select(`v.id AS variant_id, p.id AS product_id, p.name AS product_name, v.sku, `+model.VariantLabelSQL+` AS variant_label, v.price`).
		Joins("JOIN products p ON p.id = v.product_id").
		Where("v.id IN ?", ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]entity.PriceAlert, len(rows))
	for _, x := range rows {
		out[x.VariantID] = entity.PriceAlert{VariantID: x.VariantID, ProductID: x.ProductID, ProductName: x.ProductName,
			SKU: x.SKU, VariantLabel: x.VariantLabel, Price: x.Price}
	}
	return out, nil
}

func (r *Repository) LastPurchaseCosts(ctx context.Context, tx *gorm.DB, ids []string) (map[string]decimal.Decimal, error) {
	var rows []struct {
		ID               string
		LastPurchaseCost decimal.Decimal
	}
	if err := r.conn(ctx, tx).Table("product_variants").Select("id, last_purchase_cost").
		Where("id IN ? AND last_purchase_cost IS NOT NULL", ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]decimal.Decimal, len(rows))
	for _, x := range rows {
		out[x.ID] = x.LastPurchaseCost
	}
	return out, nil
}

func (r *Repository) FIFOLayersIntact(ctx context.Context, tx *gorm.DB, movementIDs []string) (bool, error) {
	if len(movementIDs) == 0 {
		return true, nil
	}
	var used bool
	err := r.conn(ctx, tx).Raw(`SELECT EXISTS (
        SELECT 1 FROM stock_cost_layers l JOIN stock_movements m ON m.id = l.receipt_movement_id
        WHERE l.receipt_movement_id IN ? AND l.qty_remaining < m.qty_base)`, movementIDs).Scan(&used).Error
	return !used, err
}

// --- Supplier payments ------------------------------------------------------------

type paymentRow struct {
	model.SupplierPayment
	Supplier    string
	CashAccount string
	CreatedName string
	Branch      string
}

func (p *paymentRow) toEntity() entity.SupplierPayment {
	return entity.SupplierPayment{ID: p.ID, ClientID: p.ClientID, Number: p.Number, SupplierID: p.SupplierID,
		Supplier: p.Supplier, BusinessDate: p.BusinessDate, Method: entity.PaymentMethod(p.Method),
		Reference: p.Reference, Amount: p.Amount, CashAccountID: p.CashAccountID, CashAccount: p.CashAccount,
		Status: entity.PaymentStatus(p.Status), Notes: p.Notes, VoidReason: p.VoidReason, CreatedBy: p.CreatedBy,
		CreatedName: p.CreatedName, VoidedAt: p.VoidedAt, CreatedAt: p.CreatedAt, Branch: p.Branch}
}

func (r *Repository) paymentQuery(db *gorm.DB) *gorm.DB {
	return db.Table("supplier_payments sp").
		Select(`sp.*, COALESCE(s.name, '') AS supplier, COALESCE(c.name, '') AS cash_account,
			COALESCE(a.name, '') AS created_name, COALESCE((SELECT br.name FROM branches br WHERE br.id = sp.branch_id), '') AS branch`).
		Joins("LEFT JOIN suppliers s ON s.id = sp.supplier_id").
		Joins("LEFT JOIN cash_accounts c ON c.id = sp.cash_account_id").
		Joins("LEFT JOIN admins a ON a.id = sp.created_by")
}

func (r *Repository) ListPayments(ctx context.Context, f entity.SupplierPaymentFilter) (*entity.SupplierPaymentList, error) {
	q := branch.Where(ctx, r.paymentQuery(r.db.WithContext(ctx)), "sp.branch_id")
	if len(f.Statuses) > 0 {
		q = q.Where("sp.status IN ?", f.Statuses)
	}
	if f.SupplierID != "" {
		q = q.Where("sp.supplier_id = ?", f.SupplierID)
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where("(sp.number ILIKE ? OR sp.reference ILIKE ? OR s.name ILIKE ?)", p, p, p)
	}
	var rows []paymentRow
	if err := q.Order("sp.created_at DESC, sp.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.SupplierPaymentList{Items: make([]entity.SupplierPayment, 0, len(rows))}
	for i := range rows {
		if i == f.Limit {
			out.HasMore = true
			break
		}
		out.Items = append(out.Items, rows[i].toEntity())
	}
	return out, nil
}

func (r *Repository) getPayment(db *gorm.DB, where string, arg any) (*entity.SupplierPayment, error) {
	var row paymentRow
	res := r.paymentQuery(db).Where(where, arg).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	p := row.toEntity()
	if err := db.Table("supplier_payment_allocations a").
		Select("a.purchase_id, COALESCE(p.number, '') AS number, a.amount").
		Joins("JOIN purchases p ON p.id = a.purchase_id").
		Where("a.supplier_payment_id = ?", p.ID).Order("p.business_date, p.id").Scan(&p.Allocations).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *Repository) GetPayment(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.SupplierPayment, error) {
	db := r.conn(ctx, tx)
	if lock {
		var m model.SupplierPayment
		if err := lockQ(db, true).Where("id = ?", id).Take(&m).Error; err != nil {
			return nil, err
		}
	}
	return r.getPayment(branch.Owned(ctx, db, "sp.branch_id"), "sp.id = ?", id)
}

func (r *Repository) PaymentByClientID(ctx context.Context, tx *gorm.DB, clientID string) (*entity.SupplierPayment, error) {
	return r.getPayment(r.conn(ctx, tx), "sp.client_id = ?", clientID)
}

func (r *Repository) CreatePayment(ctx context.Context, tx *gorm.DB, p *entity.SupplierPayment) error {
	db := tx.WithContext(ctx)
	if err := db.Create(&model.SupplierPayment{ID: p.ID, ClientID: p.ClientID, Number: p.Number,
		SupplierID: p.SupplierID, BranchID: p.BranchID, BusinessDate: p.BusinessDate, Method: string(p.Method), Reference: p.Reference,
		Amount: p.Amount, CashAccountID: p.CashAccountID, Status: string(entity.PaymentPosted), Notes: p.Notes,
		CreatedBy: p.CreatedBy, CreatedAt: clock.Now()}).Error; err != nil {
		return err
	}
	if len(p.Allocations) == 0 {
		return nil
	}
	rows := make([]model.SupplierPaymentAllocation, len(p.Allocations))
	for i, a := range p.Allocations {
		rows[i] = model.SupplierPaymentAllocation{SupplierPaymentID: p.ID, PurchaseID: a.PurchaseID, Amount: a.Amount}
	}
	return db.Create(&rows).Error
}

func (r *Repository) VoidPayment(ctx context.Context, tx *gorm.DB, id, actor, reason string, at time.Time) error {
	var by *string
	if actor != "" {
		by = &actor
	}
	return tx.WithContext(ctx).Model(&model.SupplierPayment{}).Where("id = ?", id).Updates(map[string]any{
		"status": string(entity.PaymentVoided), "void_reason": reason, "voided_by": by, "voided_at": at,
	}).Error
}

func (r *Repository) PaymentsOf(ctx context.Context, tx *gorm.DB, purchaseID string) ([]entity.SupplierPayment, error) {
	var ids []string
	db := r.conn(ctx, tx)
	if err := db.Table("supplier_payment_allocations a").Select("a.supplier_payment_id").
		Joins("JOIN supplier_payments sp ON sp.id = a.supplier_payment_id").
		Where("a.purchase_id = ? AND sp.status = 'posted'", purchaseID).Scan(&ids).Error; err != nil {
		return nil, err
	}
	out := make([]entity.SupplierPayment, 0, len(ids))
	for _, id := range ids {
		p, err := r.getPayment(db, "sp.id = ?", id)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, nil
}

func (r *Repository) Payables(ctx context.Context, today time.Time) ([]entity.Payable, error) {
	var rows []entity.Payable
	err := branch.Where(ctx, r.db.WithContext(ctx).Table("purchases p"), "p.branch_id").
		Select(`s.id AS supplier_id, s.code AS supplier_code, s.name AS supplier,
			sum(p.total_amount - p.paid_amount) AS debt,
			COALESCE(sum(p.total_amount - p.paid_amount) FILTER (WHERE p.due_date < ?), 0) AS overdue,
			COALESCE(sum(p.total_amount - p.paid_amount) FILTER (WHERE p.due_date >= ? AND p.due_date <= ?), 0) AS due_soon,
			count(*) AS invoices, min(p.due_date) AS next_due, string_agg(DISTINCT b.name, ', ') AS branch`, today, today, today.AddDate(0, 0, 7)).
		Joins("JOIN suppliers s ON s.id = p.supplier_id").
		Joins("JOIN branches b ON b.id = p.branch_id").
		Where("p.status = 'posted' AND p.paid_amount < p.total_amount").
		Group("s.id, s.code, s.name").
		Order("min(p.due_date) NULLS LAST, lower(s.name)").Scan(&rows).Error
	return rows, err
}

// --- Purchase returns -------------------------------------------------------------

func (r *Repository) ListReturns(ctx context.Context, f entity.StockDocFilter) (*entity.PurchaseReturnList, error) {
	q := r.db.WithContext(ctx).Table("purchase_returns d").
		Select(`d.id, d.number, s.name AS supplier, w.name AS warehouse, (SELECT br.name FROM branches br WHERE br.id = d.branch_id) AS branch,
			d.business_date, d.settlement,
			d.total_amount, d.status, d.created_at,
			(SELECT count(*) FROM purchase_return_lines l WHERE l.purchase_return_id = d.id) AS lines`).
		Joins("JOIN warehouses w ON w.id = d.warehouse_id").
		Joins("JOIN suppliers s ON s.id = d.supplier_id")
	q = branch.Where(ctx, q, "d.branch_id")
	if len(f.Statuses) > 0 {
		q = q.Where("d.status IN ?", f.Statuses)
	}
	if f.WarehouseID != "" {
		q = q.Where("d.warehouse_id = ?", f.WarehouseID)
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where("(d.number ILIKE ? OR s.name ILIKE ? OR d.notes ILIKE ?)", p, p, p)
	}
	var rows []entity.PurchaseReturnSummary
	if err := q.Order("d.created_at DESC, d.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.PurchaseReturnList{Items: rows}
	if len(rows) > f.Limit {
		out.Items, out.HasMore = rows[:f.Limit], true
	}
	if out.Items == nil {
		out.Items = []entity.PurchaseReturnSummary{}
	}
	return out, nil
}

func (r *Repository) GetReturn(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.PurchaseReturn, error) {
	db := r.conn(ctx, tx)
	var m model.PurchaseReturn
	if err := branch.Owned(ctx, lockQ(db, lock), "branch_id").Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	var n struct {
		Supplier, Warehouse, PurchaseNumber, RefundCashAccount, CreatedName, PostedName string
	}
	if err := db.Table("purchase_returns d").
		Select(`s.name AS supplier, w.name AS warehouse, COALESCE(p.number, '') AS purchase_number,
			COALESCE(c.name, '') AS refund_cash_account, COALESCE(ca.name, '') AS created_name,
			COALESCE(pa.name, '') AS posted_name`).
		Joins("JOIN suppliers s ON s.id = d.supplier_id").
		Joins("JOIN warehouses w ON w.id = d.warehouse_id").
		Joins("LEFT JOIN purchases p ON p.id = d.purchase_id").
		Joins("LEFT JOIN cash_accounts c ON c.id = d.refund_cash_account_id").
		Joins("LEFT JOIN admins ca ON ca.id = d.created_by").
		Joins("LEFT JOIN admins pa ON pa.id = d.posted_by").
		Where("d.id = ?", id).Scan(&n).Error; err != nil {
		return nil, err
	}
	var lines []model.PurchaseReturnLine
	if err := db.Where("purchase_return_id = ?", id).Order("line_number").Find(&lines).Error; err != nil {
		return nil, err
	}
	its, err := items(db, "purchase_return_lines", "purchase_return_id", id)
	if err != nil {
		return nil, err
	}
	out := &entity.PurchaseReturn{ID: m.ID, BranchID: m.BranchID, Number: m.Number, SupplierID: m.SupplierID, Supplier: n.Supplier,
		WarehouseID: m.WarehouseID, Warehouse: n.Warehouse, PurchaseID: m.PurchaseID, PurchaseNumber: n.PurchaseNumber,
		BusinessDate: m.BusinessDate, Settlement: entity.ReturnSettlement(m.Settlement),
		RefundCashAccountID: m.RefundCashAccountID, RefundCashAccount: n.RefundCashAccount,
		TotalAmount: m.TotalAmount, CogsAmount: m.CogsAmount, Status: entity.DocStatus(m.Status),
		SupplierPaymentID: m.SupplierPaymentID, Notes: m.Notes, CreatedBy: m.CreatedBy, CreatedName: n.CreatedName,
		PostedBy: m.PostedBy, PostedName: n.PostedName, PostedAt: m.PostedAt, CreatedAt: m.CreatedAt,
		Lines: make([]entity.PurchaseReturnLine, len(lines))}
	for i, l := range lines {
		out.Lines[i] = entity.PurchaseReturnLine{ID: l.ID, LineNumber: l.LineNumber, VariantID: l.VariantID,
			BatchID: l.BatchID, UnitID: l.UomID, Factor: l.Factor, Qty: l.Qty, UnitValue: l.UnitValue,
			LineAmount: l.LineAmount, UnitCostBase: l.UnitCostBase, Item: its[l.ID]}
	}
	return out, nil
}

func returnFields(x *entity.PurchaseReturn) map[string]any {
	return map[string]any{
		"supplier_id": x.SupplierID, "warehouse_id": x.WarehouseID, "purchase_id": x.PurchaseID,
		"business_date": x.BusinessDate, "settlement": string(x.Settlement),
		"refund_cash_account_id": x.RefundCashAccountID, "total_amount": x.TotalAmount, "notes": x.Notes,
		"updated_at": clock.Now(),
	}
}

func (r *Repository) replaceReturnLines(db *gorm.DB, x *entity.PurchaseReturn) error {
	if err := db.Where("purchase_return_id = ?", x.ID).Delete(&model.PurchaseReturnLine{}).Error; err != nil {
		return err
	}
	lines := make([]model.PurchaseReturnLine, len(x.Lines))
	for i, l := range x.Lines {
		lines[i] = model.PurchaseReturnLine{ID: l.ID, PurchaseReturnID: x.ID, LineNumber: l.LineNumber,
			VariantID: l.VariantID, BatchID: l.BatchID, UomID: l.UnitID, Factor: l.Factor, Qty: l.Qty,
			UnitValue: l.UnitValue, LineAmount: l.LineAmount, UnitCostBase: l.UnitCostBase}
	}
	if len(lines) == 0 {
		return nil
	}
	return db.Create(&lines).Error
}

func (r *Repository) SaveReturn(ctx context.Context, tx *gorm.DB, x *entity.PurchaseReturn, create bool) error {
	db := tx.WithContext(ctx)
	if create {
		now := clock.Now()
		if err := db.Create(&model.PurchaseReturn{ID: x.ID, SupplierID: x.SupplierID, WarehouseID: x.WarehouseID,
			BusinessDate: x.BusinessDate, Settlement: string(x.Settlement), RefundCashAccountID: x.RefundCashAccountID,
			Status: string(entity.DocDraft), CreatedBy: x.CreatedBy, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
			return err
		}
	}
	if err := db.Model(&model.PurchaseReturn{}).Where("id = ?", x.ID).Updates(returnFields(x)).Error; err != nil {
		return err
	}
	return r.replaceReturnLines(db, x)
}

func (r *Repository) SetReturnPosted(ctx context.Context, tx *gorm.DB, x *entity.PurchaseReturn) error {
	db := tx.WithContext(ctx)
	f := returnFields(x)
	f["number"], f["status"], f["posted_by"], f["posted_at"], f["cogs_amount"], f["supplier_payment_id"] =
		x.Number, string(x.Status), x.PostedBy, x.PostedAt, x.CogsAmount, x.SupplierPaymentID
	if err := db.Model(&model.PurchaseReturn{}).Where("id = ?", x.ID).Updates(f).Error; err != nil {
		return err
	}
	return r.replaceReturnLines(db, x)
}

func (r *Repository) SetReturnStatus(ctx context.Context, tx *gorm.DB, id string, status entity.DocStatus) error {
	return tx.WithContext(ctx).Model(&model.PurchaseReturn{}).Where("id = ?", id).
		Updates(map[string]any{"status": string(status), "updated_at": clock.Now()}).Error
}

func (r *Repository) DeleteReturn(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Where("id = ?", id).Delete(&model.PurchaseReturn{}).Error
}

func (r *Repository) PurchaseLinePrice(ctx context.Context, tx *gorm.DB, purchaseID, variantID string) (*decimal.Decimal, error) {
	var rows []struct{ UnitCostBase decimal.Decimal }
	if err := r.conn(ctx, tx).Table("purchase_lines").Select("unit_cost_base").
		Where("purchase_id = ? AND variant_id = ?", purchaseID, variantID).Order("line_number").Limit(1).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0].UnitCostBase, nil
}
