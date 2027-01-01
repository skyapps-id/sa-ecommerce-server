package storesale

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/repository/model"
)

// --- Buyers -----------------------------------------------------------------------

const buyerColumns = `b.*, COALESCE((SELECT sum(s.owed_amount) FROM store_sales s WHERE s.buyer_id = b.id AND s.owed_amount > 0), 0) AS owed`

func (r *Repository) Buyers(ctx context.Context, f entity.StoreBuyerFilter) (*entity.StoreBuyerList, error) {
	q := r.db.WithContext(ctx).Table("store_buyers b").Select(buyerColumns)
	if f.Active {
		q = q.Where("b.is_active")
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where("(b.name ILIKE ? OR b.phone ILIKE ?)", p, p)
	}
	var rows []entity.StoreBuyer
	if err := q.Order("lower(b.name), b.id").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.StoreBuyerList{Items: rows}
	if len(rows) > f.Limit {
		out.Items, out.HasMore = rows[:f.Limit], true
	}
	return out, nil
}

func (r *Repository) Buyer(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StoreBuyer, error) {
	db := r.conn(ctx, tx)
	if lock {
		// First the lock, then the sum: it must see what others just sold.
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&model.StoreBuyer{}).Error; err != nil {
			return nil, err
		}
	}
	var b entity.StoreBuyer
	res := db.Table("store_buyers b").Select(buyerColumns).Where("b.id = ?", id).Scan(&b)
	if res.Error == nil && res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &b, res.Error
}

func (r *Repository) SaveBuyer(ctx context.Context, tx *gorm.DB, b *entity.StoreBuyer, create bool) error {
	db, now := tx.WithContext(ctx), clock.Now()
	if create {
		return db.Create(&model.StoreBuyer{ID: b.ID, Name: b.Name, Phone: b.Phone, Address: b.Address, Notes: b.Notes,
			CreditLimit: b.CreditLimit, IsActive: b.IsActive, CreatedAt: now, UpdatedAt: now}).Error
	}
	return db.Model(&model.StoreBuyer{}).Where("id = ?", b.ID).Updates(map[string]any{"name": b.Name, "phone": b.Phone,
		"address": b.Address, "notes": b.Notes, "credit_limit": b.CreditLimit, "is_active": b.IsActive, "updated_at": now}).Error
}

// --- Debts ------------------------------------------------------------------------

func (r *Repository) Receivables(ctx context.Context, today time.Time) ([]entity.Receivable, error) {
	rows := []entity.Receivable{}
	err := branch.Where(ctx, r.db.WithContext(ctx).Table("store_sales s"), "s.branch_id").
		Select(`b.id AS buyer_id, b.name AS buyer, b.phone, sum(s.owed_amount) AS debt,
			COALESCE(sum(s.owed_amount) FILTER (WHERE s.due_date < ?), 0) AS overdue,
			COALESCE(sum(s.owed_amount) FILTER (WHERE s.due_date BETWEEN ? AND ?), 0) AS due_soon,
			count(*) AS sales, min(s.due_date) AS next_due, string_agg(DISTINCT br.name, ', ') AS branch`, today, today, today.AddDate(0, 0, 7)).
		Joins("JOIN store_buyers b ON b.id = s.buyer_id").
		Joins("JOIN branches br ON br.id = s.branch_id").
		Where("s.owed_amount > 0").Group("b.id").
		Order("min(s.due_date), lower(b.name), b.id").Scan(&rows).Error
	return rows, err
}

func (r *Repository) OpenSales(ctx context.Context, tx *gorm.DB, buyerID, branchID string) ([]entity.OpenSale, error) {
	own := branch.Where
	if branchID != "" {
		// That branch was asked for, whichever one the dashboard shows.
		own = branch.Owned
	}
	q := own(ctx, r.conn(ctx, tx).Table("store_sales s"), "s.branch_id").
		Select("s.id, s.number, s.branch_id, b.name AS branch, s.business_date, s.due_date, s.total_amount, s.owed_amount").
		Joins("JOIN branches b ON b.id = s.branch_id").
		Where("s.buyer_id = ? AND s.owed_amount > 0", buyerID)
	if branchID != "" {
		q = q.Where("s.branch_id = ?", branchID)
	}
	if tx != nil {
		q = q.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "s"}})
	}
	rows := []entity.OpenSale{}
	return rows, q.Order("s.due_date, s.business_date, s.id").Scan(&rows).Error
}

func (r *Repository) AddOwed(ctx context.Context, tx *gorm.DB, saleID string, amount decimal.Decimal) error {
	return tx.WithContext(ctx).Model(&model.StoreSale{}).Where("id = ?", saleID).Updates(map[string]any{
		"owed_amount": gorm.Expr("owed_amount + ?", amount), "updated_at": clock.Now()}).Error
}

// --- Payments ---------------------------------------------------------------------

func payments(db *gorm.DB) *gorm.DB {
	return db.Table("receivable_payments p").
		Select("p.*, b.name AS buyer, br.name AS branch, c.name AS cash_account, COALESCE(a.name, '') AS created_name").
		Joins("JOIN store_buyers b ON b.id = p.buyer_id").
		Joins("JOIN branches br ON br.id = p.branch_id").
		Joins("JOIN cash_accounts c ON c.id = p.cash_account_id").
		Joins("LEFT JOIN admins a ON a.id = p.created_by")
}

func (r *Repository) ListPayments(ctx context.Context, f entity.ReceivablePaymentFilter) (*entity.ReceivablePaymentList, error) {
	q := branch.Where(ctx, payments(r.db.WithContext(ctx)), "p.branch_id")
	if len(f.Statuses) > 0 {
		q = q.Where("p.status IN ?", f.Statuses)
	}
	if f.BuyerID != "" {
		q = q.Where("p.buyer_id = ?", f.BuyerID)
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where(`(p.number ILIKE ? OR p.reference ILIKE ? OR b.name ILIKE ? OR b.phone ILIKE ?
			OR EXISTS (SELECT 1 FROM receivable_allocations x JOIN store_sales s ON s.id = x.store_sale_id
			           WHERE x.receivable_payment_id = p.id AND s.number ILIKE ?))`, p, p, p, p, p)
	}
	var rows []entity.ReceivablePayment
	if err := q.Order("p.created_at DESC, p.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.ReceivablePaymentList{Items: rows}
	if len(rows) > f.Limit {
		out.Items, out.HasMore = rows[:f.Limit], true
	}
	return out, nil
}

func (r *Repository) payment(db *gorm.DB, where string, arg any) (*entity.ReceivablePayment, error) {
	var p entity.ReceivablePayment
	res := payments(db).Where(where, arg).Scan(&p)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &p, db.Session(&gorm.Session{NewDB: true}).Table("receivable_allocations x").
		Select("x.store_sale_id, s.number, x.amount").
		Joins("JOIN store_sales s ON s.id = x.store_sale_id").
		Where("x.receivable_payment_id = ?", p.ID).Order("s.id").Scan(&p.Allocations).Error
}

func (r *Repository) GetPayment(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.ReceivablePayment, error) {
	db := r.conn(ctx, tx)
	if lock {
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&model.ReceivablePayment{}).Error; err != nil {
			return nil, err
		}
	}
	return r.payment(branch.Owned(ctx, db, "p.branch_id"), "p.id = ?", id)
}

func (r *Repository) PaymentByClientID(ctx context.Context, clientID string) (*entity.ReceivablePayment, error) {
	return r.payment(branch.Owned(ctx, r.db.WithContext(ctx), "p.branch_id"), "p.client_id = ?", clientID)
}

func (r *Repository) CreatePayment(ctx context.Context, tx *gorm.DB, p *entity.ReceivablePayment) error {
	db := tx.WithContext(ctx)
	if err := db.Create(&model.ReceivablePayment{ID: p.ID, ClientID: p.ClientID, Number: p.Number, BuyerID: p.BuyerID, BranchID: p.BranchID,
		BusinessDate: p.BusinessDate, Method: string(p.Method), CashAccountID: p.CashAccountID, Amount: p.Amount, Reference: p.Reference,
		Notes: p.Notes, Status: string(p.Status), CreatedBy: p.CreatedBy, CreatedAt: clock.Now()}).Error; err != nil {
		return err
	}
	rows := make([]model.ReceivableAllocation, len(p.Allocations))
	for i, a := range p.Allocations {
		rows[i] = model.ReceivableAllocation{ReceivablePaymentID: p.ID, StoreSaleID: a.StoreSaleID, Amount: a.Amount}
	}
	return db.Create(&rows).Error
}

func (r *Repository) VoidPayment(ctx context.Context, tx *gorm.DB, id string, by *string, reason string, at time.Time) error {
	return tx.WithContext(ctx).Model(&model.ReceivablePayment{}).Where("id = ?", id).Updates(map[string]any{
		"status": string(entity.PaymentVoided), "void_reason": reason, "voided_by": by, "voided_at": at}).Error
}
