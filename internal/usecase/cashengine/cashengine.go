// Package cashengine posts money in and out of cash & bank accounts (RFC 0012
// §2), in the source document's transaction: accounts are locked in id order,
// balances updated, and one ledger entry written per change. Entries are
// never edited; a voided document gets reversal entries.
package cashengine

import (
	"context"
	"sort"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

// Ref is the document a posting belongs to.
type Ref struct {
	Type         string
	ID           string
	Number       string
	BusinessDate time.Time
	UserID       *string
	Notes        string
}

// Posting is one signed change to one account.
type Posting = entity.CashPosting

type Engine struct {
	repo     repository.CashRepository
	journals usecase.JournalPosting
	// CheckOpen refuses business dates in a closed accounting period (RFC 0017
	// §6); nil accepts every date.
	CheckOpen func(ctx context.Context, tx *gorm.DB, day time.Time) error
}

func New(repo repository.CashRepository, journals usecase.JournalPosting) *Engine {
	return &Engine{repo: repo, journals: journals}
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

// Post applies postings. A cash account (physical money) never goes below
// zero; bank and e-wallet accounts may.
func (e *Engine) Post(ctx context.Context, tx *gorm.DB, ref Ref, postings []Posting) ([]entity.CashEntry, error) {
	return e.post(ctx, tx, ref, postings, false)
}

// Open gives an account its opening balance, also below zero or while it is
// switched off: the money is there, whatever its book had before.
func (e *Engine) Open(ctx context.Context, tx *gorm.DB, ref Ref, amount decimal.Decimal) ([]entity.CashEntry, error) {
	return e.post(ctx, tx, ref, []Posting{{AccountID: ref.ID, Type: entity.CashOpening, Amount: amount}}, true)
}

func (e *Engine) post(ctx context.Context, tx *gorm.DB, ref Ref, postings []Posting, reversal bool) ([]entity.CashEntry, error) {
	if len(postings) == 0 {
		return nil, nil
	}
	if e.CheckOpen != nil {
		if err := e.CheckOpen(ctx, tx, ref.BusinessDate); err != nil {
			return nil, err
		}
	}
	ids := make([]string, 0, len(postings))
	seen := map[string]bool{}
	for _, p := range postings {
		if p.Amount.IsZero() || !money.Valid(p.Amount) {
			return nil, apperror.New(apperror.ValidationFailed, "amount must be whole rupiah, not 0")
		}
		if !seen[p.AccountID] {
			seen[p.AccountID] = true
			ids = append(ids, p.AccountID)
		}
	}
	sort.Strings(ids)
	accounts, err := e.repo.LockAccounts(ctx, tx, ids)
	if err != nil {
		return nil, internal(ctx, "failed to lock cash accounts", err)
	}
	now := clock.Now()
	out := make([]entity.CashEntry, 0, len(postings))
	for _, p := range postings {
		a, ok := accounts[p.AccountID]
		if !ok {
			return nil, apperror.New(apperror.CashAccountNotFound, "cash account not found").
				WithDetails(map[string]string{"cash_account_id": p.AccountID})
		}
		// A reversal may land on an account switched off since: it only undoes.
		if !a.IsActive && !reversal {
			return nil, apperror.New(apperror.CashAccountInactive, "the cash account is switched off").
				WithDetails(map[string]string{"cash_account": a.Name})
		}
		next := a.Balance.Add(p.Amount)
		if a.Type == entity.CashTypeCash && next.IsNegative() {
			return nil, apperror.New(apperror.CashAccountInsufficient, "not enough money in the cash account").
				WithDetails(map[string]string{"cash_account": a.Name, "balance": money.String(a.Balance),
					"needed": money.String(p.Amount.Neg())})
		}
		a.Balance = next
		refID := ref.ID
		entry := entity.CashEntry{ID: utils.NewID(), CashAccountID: a.ID, EntryType: p.Type, Amount: p.Amount,
			BalanceAfter: next, ReferenceType: ref.Type, ReferenceID: &refID, ReferenceNumber: ref.Number,
			OccurredAt: now, BusinessDate: ref.BusinessDate, UserID: ref.UserID, Notes: ref.Notes}
		if err := e.repo.CreateEntry(ctx, tx, &entry); err != nil {
			return nil, internal(ctx, "failed to write cash entry", err)
		}
		// Every other entry belongs to a document with a journal of its own.
		if p.Type == entity.CashOpening {
			if err := e.journals.Post(ctx, tx, entity.LedgerCashOpening, entry.ID); err != nil {
				return nil, err
			}
		}
		out = append(out, entry)
	}
	for _, id := range ids {
		if err := e.repo.SetBalance(ctx, tx, id, accounts[id].Balance); err != nil {
			return nil, internal(ctx, "failed to save cash balance", err)
		}
	}
	return out, nil
}

// Reverse undoes every entry of a document (refType, refID) with opposite
// reversal entries under ref. Money already ticked in a bank reconciliation
// stays: untick it there first (RFC 0012 §7).
func (e *Engine) Reverse(ctx context.Context, tx *gorm.DB, ref Ref, refType, refID string) error {
	entries, err := e.repo.EntriesByReference(ctx, tx, refType, refID)
	if err != nil {
		return internal(ctx, "failed to read cash entries", err)
	}
	postings := make([]Posting, len(entries))
	for i, en := range entries {
		if en.ReconciliationID != nil {
			return apperror.New(apperror.EntryReconciled, "the money is ticked in a bank reconciliation")
		}
		postings[i] = Posting{AccountID: en.CashAccountID, Type: entity.CashReversal, Amount: en.Amount.Neg()}
	}
	_, err = e.post(ctx, tx, ref, postings, true)
	return err
}
