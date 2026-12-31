// Package finance stores cash transactions, payouts, order refunds and bank
// reconciliations (RFC 0012 §3–7).
package finance

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.FinanceRepository = (*Repository)(nil)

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

// lock holds a row until tx ends.
func (r *Repository) lock(ctx context.Context, tx *gorm.DB, table, id string) error {
	var got string
	res := tx.WithContext(ctx).Raw("SELECT id FROM "+table+" WHERE id = ? FOR UPDATE", id).Scan(&got)
	if res.Error == nil && got == "" {
		return gorm.ErrRecordNotFound
	}
	return res.Error
}

// one scans a single row, ErrRecordNotFound without any.
func one[T any](q *gorm.DB) (*T, error) {
	var rows []T
	if err := q.Limit(1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &rows[0], nil
}

// cut drops the extra row a page asked for to learn whether there are more.
func cut[T any](rows []T, limit int) ([]T, bool) {
	if len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// --- Expense categories ---------------------------------------------------------

func (r *Repository) ListCategories(ctx context.Context, activeOnly bool) ([]entity.ExpenseCategory, error) {
	q := r.db.WithContext(ctx).Table("expense_categories").Select("id, name, system_key, is_active")
	if activeOnly {
		q = q.Where("is_active")
	}
	out := []entity.ExpenseCategory{}
	return out, q.Order("sort_order, lower(name)").Scan(&out).Error
}

func (r *Repository) category(db *gorm.DB, where string, arg any) (*entity.ExpenseCategory, error) {
	return one[entity.ExpenseCategory](db.Table("expense_categories").Select("id, name, system_key, is_active").Where(where, arg))
}

func (r *Repository) GetCategory(ctx context.Context, tx *gorm.DB, id string) (*entity.ExpenseCategory, error) {
	return r.category(r.conn(ctx, tx), "id = ?", id)
}

func (r *Repository) CategoryByKey(ctx context.Context, tx *gorm.DB, key string) (*entity.ExpenseCategory, error) {
	return r.category(r.conn(ctx, tx), "system_key = ?", key)
}

func (r *Repository) SaveCategory(ctx context.Context, tx *gorm.DB, c *entity.ExpenseCategory, create bool) error {
	db := r.conn(ctx, tx)
	if create {
		return db.Exec("INSERT INTO expense_categories (id, name, is_active) VALUES (?, ?, ?)", c.ID, c.Name, c.IsActive).Error
	}
	return db.Exec("UPDATE expense_categories SET name = ?, is_active = ?, updated_at = now() WHERE id = ?",
		c.Name, c.IsActive, c.ID).Error
}

// --- Cash transactions ------------------------------------------------------------

func transactions(db *gorm.DB) *gorm.DB {
	return db.Table("cash_transactions t").
		Select(`t.*, a.name AS cash_account, COALESCE(b.name, '') AS to_cash_account,
			COALESCE(c.name, '') AS expense_category, COALESCE(u.name, '') AS created_by_name,
			COALESCE(br.name, '') AS branch, g.id AS ledger_account_id, COALESCE(g.name, '') AS ledger_account, COALESCE(g.name_en, '') AS ledger_account_en`).
		Joins("JOIN cash_accounts a ON a.id = t.cash_account_id").
		Joins("LEFT JOIN branches br ON br.id = t.branch_id").
		Joins("LEFT JOIN cash_accounts b ON b.id = t.to_cash_account_id").
		Joins("LEFT JOIN expense_categories c ON c.id = t.expense_category_id").
		Joins("LEFT JOIN cash_transaction_accounts ga ON ga.cash_transaction_id = t.id").
		Joins("LEFT JOIN ledger_accounts g ON g.id = ga.ledger_account_id").
		Joins("LEFT JOIN admins u ON u.id = t.created_by")
}

func (r *Repository) ListTransactions(ctx context.Context, f entity.CashTransactionFilter) (*entity.CashTransactionList, error) {
	q := branch.Where(ctx, transactions(r.db.WithContext(ctx)), "t.branch_id")
	if f.Type != "" {
		q = q.Where("t.type = ?", f.Type)
	}
	if len(f.Statuses) > 0 {
		q = q.Where("t.status IN ?", f.Statuses)
	}
	if f.AccountID != "" {
		q = q.Where("(t.cash_account_id = ? OR t.to_cash_account_id = ?)", f.AccountID, f.AccountID)
	}
	if f.CategoryID != "" {
		q = q.Where("t.expense_category_id = ?", f.CategoryID)
	}
	if f.From != nil {
		q = q.Where("t.business_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("t.business_date <= ?", *f.To)
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where("(t.number ILIKE ? OR t.payee ILIKE ? OR t.description ILIKE ?)", p, p, p)
	}
	rows := []entity.CashTransaction{}
	if err := q.Order("t.created_at DESC, t.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	rows, more := cut(rows, f.Limit)
	return &entity.CashTransactionList{Items: rows, HasMore: more}, nil
}

func (r *Repository) GetTransaction(ctx context.Context, tx *gorm.DB, id string) (*entity.CashTransaction, error) {
	if tx != nil {
		if err := r.lock(ctx, tx, "cash_transactions", id); err != nil {
			return nil, err
		}
	}
	return one[entity.CashTransaction](branch.Owned(ctx, transactions(r.conn(ctx, tx)), "t.branch_id").Where("t.id = ?", id))
}

func (r *Repository) TransactionByClientID(ctx context.Context, clientID string) (*entity.CashTransaction, error) {
	return one[entity.CashTransaction](branch.Owned(ctx, transactions(r.db.WithContext(ctx)), "t.branch_id").Where("t.client_id = ?", clientID))
}

func (r *Repository) CreateTransaction(ctx context.Context, tx *gorm.DB, t *entity.CashTransaction) error {
	if err := tx.WithContext(ctx).Table("cash_transactions").Create(map[string]any{
		"id": t.ID, "branch_id": t.BranchID, "client_id": t.ClientID, "number": t.Number, "type": t.Type, "business_date": t.BusinessDate,
		"cash_account_id": t.CashAccountID, "to_cash_account_id": t.ToCashAccountID,
		"expense_category_id": t.ExpenseCategoryID, "amount": t.Amount, "counted_balance": t.CountedBalance,
		"payee": t.Payee, "description": t.Description, "status": t.Status, "created_by": t.CreatedBy,
	}).Error; err != nil || t.LedgerAccountID == nil {
		return err
	}
	return tx.WithContext(ctx).Exec("INSERT INTO cash_transaction_accounts (cash_transaction_id, ledger_account_id) VALUES (?, ?)",
		t.ID, *t.LedgerAccountID).Error
}

func (r *Repository) VoidTransaction(ctx context.Context, tx *gorm.DB, id, actor, reason string, at time.Time) error {
	return tx.WithContext(ctx).Table("cash_transactions").Where("id = ?", id).Updates(map[string]any{
		"status": entity.CashTxVoided, "void_reason": reason, "voided_by": ptr(actor), "voided_at": at}).Error
}

// --- Payment channels ---------------------------------------------------------------

func channels(db *gorm.DB) *gorm.DB {
	return db.Table("payment_channels c").Select("c.*, COALESCE(a.name, '') AS cash_account").
		Joins("LEFT JOIN cash_accounts a ON a.id = c.cash_account_id")
}

func (r *Repository) ListChannels(ctx context.Context) ([]entity.PaymentChannel, error) {
	out := []entity.PaymentChannel{}
	return out, channels(r.db.WithContext(ctx)).Order("c.provider, c.label, c.id").Scan(&out).Error
}

func (r *Repository) GetChannel(ctx context.Context, tx *gorm.DB, id string) (*entity.PaymentChannel, error) {
	return one[entity.PaymentChannel](channels(r.conn(ctx, tx)).Where("c.id = ?", id))
}

func (r *Repository) EnsureChannel(ctx context.Context, tx *gorm.DB, provider, method, label string) (*entity.PaymentChannel, error) {
	db := r.conn(ctx, tx)
	find := func() (*entity.PaymentChannel, error) {
		return one[entity.PaymentChannel](channels(db).Where("c.provider = ? AND c.method = ?", provider, method))
	}
	if c, err := find(); err != gorm.ErrRecordNotFound {
		return c, err
	}
	if err := db.Exec(`INSERT INTO payment_channels (id, provider, method, label) VALUES (?, ?, ?, ?)
		ON CONFLICT (provider, method) DO NOTHING`, utils.NewID(), provider, method, label).Error; err != nil {
		return nil, err
	}
	return find()
}

func (r *Repository) UpdateChannel(ctx context.Context, tx *gorm.DB, c *entity.PaymentChannel) error {
	return r.conn(ctx, tx).Table("payment_channels").Where("id = ?", c.ID).Updates(map[string]any{
		"label": c.Label, "requires_clearing": c.RequiresClearing, "mdr_percent": c.MdrPercent, "mdr_flat": c.MdrFlat,
		"cash_account_id": c.CashAccountID, "updated_at": clock.Now()}).Error
}

func (r *Repository) SetPaymentChannel(ctx context.Context, tx *gorm.DB, paymentID, channelID string, requiresClearing bool, paid time.Time) error {
	return r.conn(ctx, tx).Table("payments").Where("id = ?", paymentID).Updates(map[string]any{
		"channel_id": channelID, "requires_clearing": requiresClearing, "paid_date": paid}).Error
}
