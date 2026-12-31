// Package cash stores cash & bank accounts and their ledger (RFC 0012 §1–2).
package cash

import (
	"context"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

var _ repository.CashRepository = (*Repository)(nil)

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

type accountRow struct {
	model.CashAccount
	HasEntries bool
}

func (a accountRow) toEntity() entity.CashAccount {
	out := entity.CashAccount{ID: a.ID, Branch: a.Branch, Code: a.Code, Name: a.Name, Type: entity.CashAccountType(a.Type),
		BankName: a.BankName, AccountNumber: a.AccountNumber, AccountHolder: a.AccountHolder, Balance: a.Balance,
		IsActive: a.IsActive, IsSystem: a.IsSystem, HasEntries: a.HasEntries, CreatedAt: a.CreatedAt}
	if a.BranchID != nil {
		out.BranchID = *a.BranchID
	}
	return out
}

const accountCols = `a.*, COALESCE((SELECT b.name FROM branches b WHERE b.id = a.branch_id), '') AS branch,
	EXISTS (SELECT 1 FROM cash_account_entries e WHERE e.cash_account_id = a.id) AS has_entries`

func (r *Repository) ListAccounts(ctx context.Context, activeOnly bool) ([]entity.CashAccount, error) {
	q := r.db.WithContext(ctx).Table("cash_accounts a").Select(accountCols)
	mine := branch.Cond(ctx, "a.branch_id")
	if activeOnly {
		// What a form may pay from: also the accounts every branch shares.
		q = q.Where("a.is_active")
		if mine != "TRUE" {
			mine = branch.OrCompany(mine, "a.branch_id")
		}
	}
	q = q.Where(mine)
	var rows []accountRow
	if err := q.Order("a.is_system DESC, a.code").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.CashAccount, len(rows))
	for i := range rows {
		out[i] = rows[i].toEntity()
	}
	return out, nil
}

// usable are the accounts an admin may move money in: their branches' and the
// company's.
func usable(ctx context.Context, col string) string {
	if branch.Company(ctx) {
		return "TRUE"
	}
	return branch.OrCompany(branch.OwnedCond(ctx, col), col)
}

func (r *Repository) GetAccount(ctx context.Context, tx *gorm.DB, id string) (*entity.CashAccount, error) {
	var row accountRow
	res := r.conn(ctx, tx).Table("cash_accounts a").Select(accountCols).Where("a.id = ?", id).Where(usable(ctx, "a.branch_id")).Scan(&row)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	a := row.toEntity()
	return &a, nil
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (r *Repository) CreateAccount(ctx context.Context, tx *gorm.DB, a *entity.CashAccount) error {
	now := clock.Now()
	return r.conn(ctx, tx).Create(&model.CashAccount{ID: a.ID, BranchID: nullable(a.BranchID), Code: a.Code, Name: a.Name, Type: string(a.Type),
		BankName: a.BankName, AccountNumber: a.AccountNumber, AccountHolder: a.AccountHolder, Balance: decimal.Zero,
		IsActive: true, CreatedAt: now, UpdatedAt: now}).Error
}

func (r *Repository) UpdateAccount(ctx context.Context, tx *gorm.DB, a *entity.CashAccount) error {
	return r.conn(ctx, tx).Model(&model.CashAccount{}).Where("id = ?", a.ID).Updates(map[string]any{
		"branch_id": nullable(a.BranchID), "code": a.Code, "name": a.Name, "type": string(a.Type), "bank_name": a.BankName,
		"account_number": a.AccountNumber, "account_holder": a.AccountHolder, "updated_at": clock.Now(),
	}).Error
}

func (r *Repository) SetAccountActive(ctx context.Context, tx *gorm.DB, id string, active bool) error {
	return r.conn(ctx, tx).Model(&model.CashAccount{}).Where("id = ?", id).
		Updates(map[string]any{"is_active": active, "updated_at": clock.Now()}).Error
}

func (r *Repository) LockAccounts(ctx context.Context, tx *gorm.DB, ids []string) (map[string]*entity.CashAccount, error) {
	var rows []model.CashAccount
	// NO KEY: a document pointing at the account already holds a key share on it
	// through its foreign key. FOR UPDATE would wait for every other document's
	// share, and two documents would wait for each other.
	if err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Where("id IN ?", ids).
		Where(usable(ctx, "branch_id")).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]*entity.CashAccount, len(rows))
	for i := range rows {
		a := accountRow{CashAccount: rows[i]}.toEntity()
		out[a.ID] = &a
	}
	return out, nil
}

func (r *Repository) SetBalance(ctx context.Context, tx *gorm.DB, id string, balance decimal.Decimal) error {
	return tx.WithContext(ctx).Model(&model.CashAccount{}).Where("id = ?", id).
		Updates(map[string]any{"balance": balance, "updated_at": clock.Now()}).Error
}

func (r *Repository) CreateEntry(ctx context.Context, tx *gorm.DB, e *entity.CashEntry) error {
	return tx.WithContext(ctx).Create(&model.CashAccountEntry{ID: e.ID, CashAccountID: e.CashAccountID,
		EntryType: string(e.EntryType), Amount: e.Amount, BalanceAfter: e.BalanceAfter, ReferenceType: e.ReferenceType,
		ReferenceID: e.ReferenceID, ReferenceNumber: e.ReferenceNumber, OccurredAt: e.OccurredAt,
		BusinessDate: e.BusinessDate, UserID: e.UserID, Notes: e.Notes}).Error
}

func toEntry(m *model.CashAccountEntry) entity.CashEntry {
	return entity.CashEntry{ID: m.ID, CashAccountID: m.CashAccountID, EntryType: entity.CashEntryType(m.EntryType),
		Amount: m.Amount, BalanceAfter: m.BalanceAfter, ReferenceType: m.ReferenceType, ReferenceID: m.ReferenceID,
		ReferenceNumber: m.ReferenceNumber, OccurredAt: m.OccurredAt, BusinessDate: m.BusinessDate, UserID: m.UserID,
		Notes: m.Notes, ReconciliationID: m.ReconciliationID}
}

func (r *Repository) EntriesByReference(ctx context.Context, tx *gorm.DB, refType, refID string) ([]entity.CashEntry, error) {
	var rows []model.CashAccountEntry
	q := r.conn(ctx, tx)
	if tx != nil {
		// Not ticked in a bank reconciliation meanwhile.
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Where("reference_type = ? AND reference_id = ? AND entry_type <> 'reversal'", refType, refID).
		Order("occurred_at, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.CashEntry, len(rows))
	for i := range rows {
		out[i] = toEntry(&rows[i])
	}
	return out, nil
}

type entryRow struct {
	model.CashAccountEntry
	UserName string
}

func (r *Repository) Entries(ctx context.Context, f entity.CashEntryFilter) (*entity.CashEntryList, error) {
	q := r.db.WithContext(ctx).Table("cash_account_entries e").
		Select("e.*, COALESCE(a.name, '') AS user_name").
		Joins("LEFT JOIN admins a ON a.id = e.user_id").
		Where("e.cash_account_id = ?", f.AccountID)
	if f.From != nil {
		q = q.Where("e.business_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("e.business_date <= ?", *f.To)
	}
	var rows []entryRow
	if err := q.Order("e.occurred_at DESC, e.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := &entity.CashEntryList{Items: make([]entity.CashEntry, 0, len(rows))}
	for i := range rows {
		if i == f.Limit {
			out.HasMore = true
			break
		}
		e := toEntry(&rows[i].CashAccountEntry)
		e.UserName = rows[i].UserName
		out.Items = append(out.Items, e)
	}
	return out, nil
}
