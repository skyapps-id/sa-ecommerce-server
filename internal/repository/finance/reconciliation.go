package finance

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
)

func reconciliations(db *gorm.DB) *gorm.DB {
	return db.Table("bank_reconciliations r").
		Select(`r.*, a.name AS cash_account, COALESCE(u.name, '') AS created_by_name,
			COALESCE(v.name, '') AS completed_by_name, t.ticked_count, t.ticked_amount`).
		Joins("JOIN cash_accounts a ON a.id = r.cash_account_id").
		Joins("LEFT JOIN admins u ON u.id = r.created_by").
		Joins("LEFT JOIN admins v ON v.id = r.completed_by").
		Joins(`CROSS JOIN LATERAL (SELECT count(*) AS ticked_count, COALESCE(sum(e.amount), 0) AS ticked_amount
			FROM cash_account_entries e WHERE e.reconciliation_id = r.id) t`)
}

func (r *Repository) ListReconciliations(ctx context.Context, f entity.ReconciliationFilter) (*entity.BankReconciliationList, error) {
	q := reconciliations(r.db.WithContext(ctx))
	if len(f.Statuses) > 0 {
		q = q.Where("r.status IN ?", f.Statuses)
	}
	if f.AccountID != "" {
		q = q.Where("r.cash_account_id = ?", f.AccountID)
	}
	rows := []entity.BankReconciliation{}
	if err := q.Order("r.statement_date DESC, r.created_at DESC, r.id DESC").Offset((f.Page - 1) * f.Limit).
		Limit(f.Limit + 1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	rows, more := cut(rows, f.Limit)
	return &entity.BankReconciliationList{Items: rows, HasMore: more}, nil
}

func (r *Repository) GetReconciliation(ctx context.Context, tx *gorm.DB, id string) (*entity.BankReconciliation, error) {
	if tx != nil {
		if err := r.lock(ctx, tx, "bank_reconciliations", id); err != nil {
			return nil, err
		}
	}
	return one[entity.BankReconciliation](reconciliations(r.conn(ctx, tx)).Where("r.id = ?", id))
}

func (r *Repository) LatestCompleted(ctx context.Context, tx *gorm.DB, accountID string) (*entity.BankReconciliation, error) {
	return one[entity.BankReconciliation](reconciliations(r.conn(ctx, tx)).
		Where("r.cash_account_id = ? AND r.status = 'completed'", accountID).
		Order("r.statement_date DESC, r.completed_at DESC"))
}

func (r *Repository) CreateReconciliation(ctx context.Context, tx *gorm.DB, b *entity.BankReconciliation, actor string) error {
	return tx.WithContext(ctx).Table("bank_reconciliations").Create(map[string]any{
		"id": b.ID, "number": b.Number, "cash_account_id": b.CashAccountID, "statement_date": b.StatementDate,
		"opening_date": b.OpeningDate, "opening_balance": b.OpeningBalance, "statement_balance": b.StatementBalance,
		"status": b.Status, "notes": b.Notes, "created_by": ptr(actor)}).Error
}

func (r *Repository) SaveReconciliation(ctx context.Context, tx *gorm.DB, b *entity.BankReconciliation) error {
	return tx.WithContext(ctx).Table("bank_reconciliations").Where("id = ?", b.ID).Updates(map[string]any{
		"statement_date": b.StatementDate, "statement_balance": b.StatementBalance, "notes": b.Notes,
		"status": b.Status, "completed_by": b.CompletedBy, "completed_at": b.CompletedAt, "updated_at": clock.Now()}).Error
}

func (r *Repository) DeleteReconciliation(ctx context.Context, tx *gorm.DB, id string) error {
	db := tx.WithContext(ctx)
	if err := db.Exec("UPDATE cash_account_entries SET reconciliation_id = NULL WHERE reconciliation_id = ?", id).Error; err != nil {
		return err
	}
	return db.Exec("DELETE FROM bank_reconciliations WHERE id = ?", id).Error
}

func (r *Repository) ReconciliationEntries(ctx context.Context, b *entity.BankReconciliation, page, limit int) (*entity.CashEntryList, error) {
	q := r.db.WithContext(ctx).Table("cash_account_entries e").Select("e.*, COALESCE(u.name, '') AS user_name").
		Joins("LEFT JOIN admins u ON u.id = e.user_id")
	if b.Status == entity.ReconciliationDraft {
		q = q.Where(`(e.reconciliation_id = ? OR (e.reconciliation_id IS NULL AND e.cash_account_id = ?
			AND e.business_date <= ?))`, b.ID, b.CashAccountID, b.StatementDate)
	} else {
		q = q.Where("e.reconciliation_id = ?", b.ID)
	}
	rows := []entity.CashEntry{}
	if err := q.Order("e.business_date, e.occurred_at, e.id").Offset((page - 1) * limit).Limit(limit + 1).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	rows, more := cut(rows, limit)
	return &entity.CashEntryList{Items: rows, HasMore: more}, nil
}

func (r *Repository) Tick(ctx context.Context, tx *gorm.DB, b *entity.BankReconciliation, ids []string) error {
	q := tx.WithContext(ctx).Table("cash_account_entries").
		Where("cash_account_id = ? AND business_date <= ? AND reconciliation_id IS NULL", b.CashAccountID, b.StatementDate)
	if ids != nil {
		q = q.Where("id IN ?", ids)
	}
	return q.Update("reconciliation_id", b.ID).Error
}

func (r *Repository) Untick(ctx context.Context, tx *gorm.DB, b *entity.BankReconciliation, ids []string) error {
	q := tx.WithContext(ctx).Table("cash_account_entries").Where("reconciliation_id = ?", b.ID)
	if ids != nil {
		q = q.Where("id IN ?", ids)
	}
	return q.Update("reconciliation_id", nil).Error
}

func (r *Repository) UntickAfter(ctx context.Context, tx *gorm.DB, id string, day time.Time) error {
	return tx.WithContext(ctx).Exec(
		"UPDATE cash_account_entries SET reconciliation_id = NULL WHERE reconciliation_id = ? AND business_date > ?", id, day).Error
}
