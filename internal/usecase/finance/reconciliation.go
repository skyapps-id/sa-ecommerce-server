package finance

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/utils"
)

// Bank reconciliation (RFC 0012 §7): the ledger entries that are on the bank
// statement are ticked until they explain its balance exactly.

func (u *Usecase) ListReconciliations(ctx context.Context, f entity.ReconciliationFilter) (*entity.BankReconciliationList, error) {
	pageOf(&f.Page, &f.Limit, 20)
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "draft or completed")
		}
	}
	if f.AccountID != "" && !validID(f.AccountID) {
		return nil, invalid("cash_account_id", "unknown account")
	}
	out, err := u.Repo.ListReconciliations(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list bank reconciliations", err)
	}
	return out, nil
}

func (u *Usecase) reconciliation(ctx context.Context, tx *gorm.DB, id string) (*entity.BankReconciliation, error) {
	if !validID(id) {
		return nil, docNotFound()
	}
	r, err := u.Repo.GetReconciliation(ctx, tx, id)
	if err := found(ctx, err, docNotFound(), "failed to read bank reconciliation"); err != nil {
		return nil, err
	}
	return r, nil
}

func (u *Usecase) GetReconciliation(ctx context.Context, id string) (*entity.BankReconciliation, error) {
	return u.reconciliation(ctx, nil, id)
}

func (u *Usecase) ReconciliationEntries(ctx context.Context, id string, page, limit int) (*entity.CashEntryList, error) {
	r, err := u.reconciliation(ctx, nil, id)
	if err != nil {
		return nil, err
	}
	pageOf(&page, &limit, 100)
	out, err := u.Repo.ReconciliationEntries(ctx, r, page, limit)
	if err != nil {
		return nil, internal(ctx, "failed to list cash entries", err)
	}
	return out, nil
}

// change runs fn on a draft held for the transaction, and returns it afterwards.
func (u *Usecase) change(ctx context.Context, id string, fn func(tx *gorm.DB, r *entity.BankReconciliation) error) (*entity.BankReconciliation, error) {
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		r, err := u.reconciliation(ctx, tx, id)
		if err != nil {
			return err
		}
		if r.Status != entity.ReconciliationDraft {
			return apperror.New(apperror.DocumentNotDraft, "the reconciliation is completed; reopen it first")
		}
		return fn(tx, r)
	})
	if err != nil {
		return nil, err
	}
	return u.reconciliation(ctx, nil, id)
}

func errDraftExists() error {
	return apperror.New(apperror.ReconciliationDraftExists, "this account already has an open reconciliation")
}

func validStatement(r *entity.BankReconciliation, in entity.BankReconciliationInput) error {
	if in.StatementDate == nil {
		return invalid("statement_date", "required")
	}
	day, err := dateOr("statement_date", in.StatementDate)
	if err != nil {
		return err
	}
	if r.OpeningDate != nil && day.Before(*r.OpeningDate) {
		return invalid("statement_date", "not before the last reconciled statement")
	}
	if !money.Valid(in.StatementBalance) {
		return invalid("statement_balance", "whole rupiah")
	}
	r.StatementDate, r.StatementBalance = day, in.StatementBalance
	r.Notes, err = text("notes", in.Notes, 500)
	return err
}

// CreateReconciliation opens at the last completed statement's balance, 0 the
// first time (so the opening entry is ticked too).
func (u *Usecase) CreateReconciliation(ctx context.Context, actor string, in entity.BankReconciliationInput) (*entity.BankReconciliation, error) {
	r := &entity.BankReconciliation{ID: utils.NewID(), CashAccountID: in.CashAccountID, Status: entity.ReconciliationDraft}
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		a, err := u.account(ctx, tx, "cash_account_id", in.CashAccountID)
		if err != nil {
			return err
		}
		if a.Type == entity.CashTypeCash {
			return invalid("cash_account_id", "a bank or e-wallet account")
		}
		last, err := u.Repo.LatestCompleted(ctx, tx, a.ID)
		if err == nil {
			r.OpeningDate, r.OpeningBalance = &last.StatementDate, last.StatementBalance
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return internal(ctx, "failed to read bank reconciliations", err)
		}
		if err := validStatement(r, in); err != nil {
			return err
		}
		if r.Number, err = u.Numbers.Next(ctx, tx, entity.DocBankReconciliation, clock.Today()); err != nil {
			return internal(ctx, "failed to take document number", err)
		}
		if err := u.Repo.CreateReconciliation(ctx, tx, r, actor); isUnique(err) {
			return errDraftExists()
		} else if err != nil {
			return internal(ctx, "failed to save bank reconciliation", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.reconciliation(ctx, nil, r.ID)
}

func (u *Usecase) UpdateReconciliation(ctx context.Context, id string, in entity.BankReconciliationInput) (*entity.BankReconciliation, error) {
	return u.change(ctx, id, func(tx *gorm.DB, r *entity.BankReconciliation) error {
		if err := validStatement(r, in); err != nil {
			return err
		}
		if err := u.Repo.SaveReconciliation(ctx, tx, r); err != nil {
			return internal(ctx, "failed to save bank reconciliation", err)
		}
		if err := u.Repo.UntickAfter(ctx, tx, r.ID, r.StatementDate); err != nil {
			return internal(ctx, "failed to untick entries", err)
		}
		return nil
	})
}

func (u *Usecase) DeleteReconciliation(ctx context.Context, id string) error {
	return u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		r, err := u.reconciliation(ctx, tx, id)
		if err != nil {
			return err
		}
		if r.Status != entity.ReconciliationDraft {
			return apperror.New(apperror.DocumentNotDraft, "only a draft can be deleted")
		}
		if err := u.Repo.DeleteReconciliation(ctx, tx, r.ID); err != nil {
			return internal(ctx, "failed to delete bank reconciliation", err)
		}
		return nil
	})
}

func (u *Usecase) Tick(ctx context.Context, id string, in entity.ReconciliationTickInput) (*entity.BankReconciliation, error) {
	ids := in.EntryIDs
	if in.All {
		ids = nil
	} else {
		if len(ids) == 0 || len(ids) > 1000 {
			return nil, invalid("entry_ids", "1 to 1000, or all")
		}
		for _, e := range ids {
			if !validID(e) {
				return nil, invalid("entry_ids", "unknown entry")
			}
		}
	}
	return u.change(ctx, id, func(tx *gorm.DB, r *entity.BankReconciliation) error {
		op := u.Repo.Untick
		if in.Ticked {
			op = u.Repo.Tick
		}
		if err := op(ctx, tx, r, ids); err != nil {
			return internal(ctx, "failed to tick entries", err)
		}
		return nil
	})
}

func (u *Usecase) Adjust(ctx context.Context, actor, id string, in entity.ReconciliationAdjustInput) (*entity.BankReconciliation, error) {
	client, err := clientID(in.ClientID)
	if err != nil {
		return nil, err
	}
	if _, err := u.Repo.TransactionByClientID(ctx, client); err == nil {
		// Sent again: it was booked and ticked the first time.
		return u.reconciliation(ctx, nil, id)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, internal(ctx, "failed to read cash transaction", err)
	}
	r, err := u.change(ctx, id, func(tx *gorm.DB, r *entity.BankReconciliation) error {
		day := r.StatementDate
		if in.Date != nil {
			if in.Date.After(day) {
				return invalid("date", "on or before the statement date")
			}
			day = *in.Date
		}
		t := entity.CashTransactionInput{ClientID: client, Type: entity.CashTxOtherIncome, BusinessDate: &day,
			CashAccountID: r.CashAccountID, Amount: in.Amount, Description: in.Description}
		if !in.Income {
			c, err := u.Repo.CategoryByKey(ctx, tx, entity.ExpenseBankFee)
			if err != nil {
				return internal(ctx, "failed to read expense category", err)
			}
			t.Type, t.ExpenseCategoryID = entity.CashTxExpense, &c.ID
		}
		saved, err := u.post(ctx, tx, actor, t)
		if err != nil {
			return err
		}
		entries, err := u.Cash.EntriesByReference(ctx, tx, entity.RefCashTransaction, saved.ID)
		if err != nil {
			return internal(ctx, "failed to read cash entries", err)
		}
		ids := make([]string, len(entries))
		for i, e := range entries {
			ids[i] = e.ID
		}
		if err := u.Repo.Tick(ctx, tx, r, ids); err != nil {
			return internal(ctx, "failed to tick entries", err)
		}
		return nil
	})
	if isUnique(err) {
		return u.reconciliation(ctx, nil, id)
	}
	return r, err
}

func (u *Usecase) Complete(ctx context.Context, actor, id string) (*entity.BankReconciliation, error) {
	return u.change(ctx, id, func(tx *gorm.DB, r *entity.BankReconciliation) error {
		if d := r.Difference(); !d.IsZero() {
			return apperror.New(apperror.ReconciliationUnbalanced, "the ticked entries do not explain the statement").
				WithDetails(map[string]string{"difference": money.String(d)})
		}
		now := clock.Now()
		r.Status, r.CompletedBy, r.CompletedAt = entity.ReconciliationCompleted, actorPtr(actor), &now
		if err := u.Repo.SaveReconciliation(ctx, tx, r); err != nil {
			return internal(ctx, "failed to save bank reconciliation", err)
		}
		return nil
	})
}

// Reopen turns the account's latest completed reconciliation back into a draft.
func (u *Usecase) Reopen(ctx context.Context, id string) (*entity.BankReconciliation, error) {
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		r, err := u.reconciliation(ctx, tx, id)
		if err != nil {
			return err
		}
		if r.Status != entity.ReconciliationCompleted {
			return invalid("status", "it is still open")
		}
		last, err := u.Repo.LatestCompleted(ctx, tx, r.CashAccountID)
		if err != nil {
			return internal(ctx, "failed to read bank reconciliations", err)
		}
		if last.ID != r.ID {
			return apperror.New(apperror.ReconciliationNotLatest, "only the account's latest reconciliation can be reopened")
		}
		r.Status, r.CompletedBy, r.CompletedAt = entity.ReconciliationDraft, nil, nil
		if err := u.Repo.SaveReconciliation(ctx, tx, r); isUnique(err) {
			return errDraftExists()
		} else if err != nil {
			return internal(ctx, "failed to save bank reconciliation", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.reconciliation(ctx, nil, id)
}
