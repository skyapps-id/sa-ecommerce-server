// Package finance is RFC 0012 §3–7, ported from SA-POS: cash transactions,
// gateway payouts, order refunds and bank reconciliation. Balances only move
// through the cash engine.
package finance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/usecase/numbering"
	"sa-ecommerce/server/internal/utils"
)

var (
	_ usecase.FinanceUsecase = (*Usecase)(nil)
	_ usecase.OrderMoney     = (*Usecase)(nil)
	_ usecase.CashDeposits   = (*Usecase)(nil)
	_ usecase.CashBooking    = (*Usecase)(nil)
)

type Deps struct {
	Repo     repository.FinanceRepository
	Cash     repository.CashRepository
	Ledger   repository.LedgerRepository
	CashBook *cashengine.Engine
	Numbers  *numbering.Numbering
	Journals usecase.JournalPosting
	TM       usecase.TransactionManager
}

type Usecase struct {
	Deps
}

func NewUsecase(d Deps) *Usecase { return &Usecase{Deps: d} }

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func docNotFound() error { return apperror.New(apperror.DocumentNotFound, "document not found") }

// found turns a missing row into missing, anything else into an internal error.
func found(ctx context.Context, err, missing error, msg string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return missing
	}
	return internal(ctx, msg, err)
}

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

func actorPtr(actor string) *string {
	if actor == "" {
		return nil
	}
	return &actor
}

func text(field, s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", invalid(field, fmt.Sprintf("at most %d characters", max))
	}
	return s, nil
}

func reasonText(s string) (string, error) {
	s, err := text("reason", s, 300)
	if err == nil && s == "" {
		return "", invalid("reason", "required")
	}
	return s, err
}

func clientID(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return "", invalid("client_id", "required, at most 64 characters")
	}
	return s, nil
}

func pageOf(page, limit *int, def int) {
	if *page < 1 {
		*page = 1
	}
	if *limit < 1 || *limit > 200 {
		*limit = def
	}
}

// dateOr defaults a business date to today; the future is refused.
func dateOr(field string, d *time.Time) (time.Time, error) {
	today := clock.Today()
	if d == nil {
		return today, nil
	}
	if d.After(today) {
		return time.Time{}, invalid(field, "cannot be in the future")
	}
	return *d, nil
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (u *Usecase) account(ctx context.Context, tx *gorm.DB, field, id string) (*entity.CashAccount, error) {
	if !validID(id) {
		return nil, invalid(field, "required")
	}
	a, err := u.Cash.GetAccount(ctx, tx, id)
	if err := found(ctx, err, invalid(field, "unknown account"), "failed to read cash account"); err != nil {
		return nil, err
	}
	return a, nil
}

// --- Expense categories ---------------------------------------------------------

func (u *Usecase) Categories(ctx context.Context, activeOnly bool) ([]entity.ExpenseCategory, error) {
	out, err := u.Repo.ListCategories(ctx, activeOnly)
	if err != nil {
		return nil, internal(ctx, "failed to list expense categories", err)
	}
	return out, nil
}

func (u *Usecase) SaveCategory(ctx context.Context, id, name string, active bool) (*entity.ExpenseCategory, error) {
	missing := apperror.New(apperror.ExpenseCategoryNotFound, "expense category not found")
	c := &entity.ExpenseCategory{ID: id}
	if id != "" {
		if !validID(id) {
			return nil, missing
		}
		var err error
		c, err = u.Repo.GetCategory(ctx, nil, id)
		if err := found(ctx, err, missing, "failed to read expense category"); err != nil {
			return nil, err
		}
	} else {
		c.ID = utils.NewID()
	}
	name, err := text("name", name, 100)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, invalid("name", "required")
	}
	if !active && c.SystemKey != nil && *c.SystemKey == entity.ExpenseBankFee {
		return nil, invalid("is_active", "bank reconciliation books charges here")
	}
	c.Name, c.IsActive = name, active
	if err := u.Repo.SaveCategory(ctx, nil, c, id == ""); err != nil {
		if isUnique(err) {
			return nil, apperror.New(apperror.ExpenseCategoryTaken, "another category has this name").
				WithDetails(map[string]string{"name": "taken"})
		}
		return nil, internal(ctx, "failed to save expense category", err)
	}
	return c, nil
}

// --- Cash transactions ------------------------------------------------------------

func (u *Usecase) ListTransactions(ctx context.Context, f entity.CashTransactionFilter) (*entity.CashTransactionList, error) {
	pageOf(&f.Page, &f.Limit, 20)
	if f.Type != "" && !f.Type.Valid() {
		return nil, invalid("type", "unknown type")
	}
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "posted or voided")
		}
	}
	if f.AccountID != "" && !validID(f.AccountID) {
		return nil, invalid("cash_account_id", "unknown account")
	}
	if f.CategoryID != "" && !validID(f.CategoryID) {
		return nil, invalid("expense_category_id", "unknown category")
	}
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.Repo.ListTransactions(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list cash transactions", err)
	}
	return out, nil
}

func (u *Usecase) transaction(ctx context.Context, tx *gorm.DB, id string) (*entity.CashTransaction, error) {
	if !validID(id) {
		return nil, docNotFound()
	}
	t, err := u.Repo.GetTransaction(ctx, tx, id)
	if err := found(ctx, err, docNotFound(), "failed to read cash transaction"); err != nil {
		return nil, err
	}
	return t, nil
}

func (u *Usecase) GetTransaction(ctx context.Context, id string) (*entity.CashTransaction, error) {
	return u.transaction(ctx, nil, id)
}

// TransactionAccounts are what account_out and account_in may name.
func (u *Usecase) TransactionAccounts(ctx context.Context) ([]entity.LedgerAccount, error) {
	all, err := u.Ledger.Accounts(ctx, nil)
	if err != nil {
		return nil, internal(ctx, "failed to list accounts", err)
	}
	return slices.DeleteFunc(all, func(a entity.LedgerAccount) bool { return !a.ForCash() }), nil
}

func (u *Usecase) CreateTransaction(ctx context.Context, actor string, in entity.CashTransactionInput) (*entity.CashTransaction, error) {
	var err error
	if in.ClientID, err = clientID(in.ClientID); err != nil {
		return nil, err
	}
	prev, err := u.Repo.TransactionByClientID(ctx, in.ClientID)
	if err == nil {
		return prev, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, internal(ctx, "failed to read cash transaction", err)
	}
	var id string
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		t, err := u.post(ctx, tx, actor, in)
		if err == nil {
			id = t.ID
		}
		return err
	})
	if isUnique(err) {
		// The same client_id won a race: it is the same transaction.
		if prev, err := u.Repo.TransactionByClientID(ctx, in.ClientID); err == nil {
			return prev, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return u.transaction(ctx, nil, id)
}

// branchOf is whose money moves: the account's branch, or for a shared account
// the one named. Someone of one branch cannot spend for the company.
func branchOf(ctx context.Context, a *entity.CashAccount, named string) (*string, error) {
	if a.BranchID != "" {
		return &a.BranchID, nil
	}
	if named == "" {
		if branch.Company(ctx) {
			return nil, nil
		}
		named = branch.Default(ctx)
	}
	if !validID(named) || !branch.Allows(ctx, named) {
		return nil, invalid("branch_id", "unknown branch")
	}
	return &named, nil
}

// post writes and books a transaction in tx.
func (u *Usecase) post(ctx context.Context, tx *gorm.DB, actor string, in entity.CashTransactionInput) (*entity.CashTransaction, error) {
	if !in.Type.Valid() {
		return nil, invalid("type", "expense, other_income, transfer, capital_in, owner_draw, account_out, account_in or adjustment")
	}
	day, err := dateOr("business_date", in.BusinessDate)
	if err != nil {
		return nil, err
	}
	t := &entity.CashTransaction{ID: utils.NewID(), ClientID: in.ClientID, Type: in.Type, BusinessDate: day,
		CashAccountID: in.CashAccountID, Amount: in.Amount, Status: entity.CashTxPosted, CreatedBy: actorPtr(actor)}
	if t.Payee, err = text("payee", in.Payee, 100); err != nil {
		return nil, err
	}
	if t.Description, err = text("description", in.Description, 500); err != nil {
		return nil, err
	}
	from, err := u.account(ctx, tx, "cash_account_id", in.CashAccountID)
	if err != nil {
		return nil, err
	}
	if t.BranchID, err = branchOf(ctx, from, in.BranchID); err != nil {
		return nil, err
	}
	if from.BranchID == "" && in.Type == entity.CashTxAdjustment && !branch.Company(ctx) {
		return nil, invalid("cash_account_id", "the balance of a shared account is the company's")
	}

	switch in.Type {
	case entity.CashTxExpense:
		if in.ExpenseCategoryID == nil || !validID(*in.ExpenseCategoryID) {
			return nil, invalid("expense_category_id", "required")
		}
		c, err := u.Repo.GetCategory(ctx, tx, *in.ExpenseCategoryID)
		if err := found(ctx, err, invalid("expense_category_id", "unknown category"), "failed to read expense category"); err != nil {
			return nil, err
		}
		if !c.IsActive {
			return nil, invalid("expense_category_id", "switched off")
		}
		t.ExpenseCategoryID = &c.ID
	case entity.CashTxAccountOut, entity.CashTxAccountIn:
		if in.LedgerAccountID == nil || !validID(*in.LedgerAccountID) {
			return nil, invalid("ledger_account_id", "required")
		}
		a, err := u.Ledger.Account(ctx, tx, *in.LedgerAccountID)
		if err := found(ctx, err, invalid("ledger_account_id", "unknown account"), "failed to read ledger account"); err != nil {
			return nil, err
		}
		if !a.ForCash() {
			return nil, invalid("ledger_account_id", "an asset or liability account that is switched on and not kept by another book")
		}
		t.LedgerAccountID = &a.ID
	case entity.CashTxTransfer:
		if in.ToCashAccountID == nil || *in.ToCashAccountID == in.CashAccountID {
			return nil, invalid("to_cash_account_id", "another account is required")
		}
		to, err := u.account(ctx, tx, "to_cash_account_id", *in.ToCashAccountID)
		if err != nil {
			return nil, err
		}
		t.ToCashAccountID = &to.ID
	case entity.CashTxAdjustment:
		if in.CountedBalance == nil || !money.Valid(*in.CountedBalance) {
			return nil, invalid("counted_balance", "required, whole rupiah")
		}
		if t.Description == "" {
			return nil, invalid("description", "required")
		}
		// The number comes before the account, as for every other document.
		if t.Number, err = u.Numbers.Next(ctx, tx, entity.DocCashTx, day); err != nil {
			return nil, internal(ctx, "failed to take document number", err)
		}
		// The difference is taken from the locked balance, so nothing posted at
		// the same moment slips in between.
		locked, err := u.Cash.LockAccounts(ctx, tx, []string{in.CashAccountID})
		if err != nil || locked[in.CashAccountID] == nil {
			return nil, internal(ctx, "failed to lock cash account", err)
		}
		a := locked[in.CashAccountID]
		if a.Type == entity.CashTypeCash && in.CountedBalance.IsNegative() {
			return nil, invalid("counted_balance", "a cash account cannot hold less than 0")
		}
		t.CountedBalance = in.CountedBalance
		if t.Amount = in.CountedBalance.Sub(a.Balance); t.Amount.IsZero() {
			return nil, invalid("counted_balance", "same as the recorded balance")
		}
	}
	if in.Type != entity.CashTxAdjustment && (!t.Amount.IsPositive() || !money.Valid(t.Amount)) {
		return nil, invalid("amount", "whole rupiah above 0")
	}

	if t.Number == "" {
		if t.Number, err = u.Numbers.Next(ctx, tx, entity.DocCashTx, day); err != nil {
			return nil, internal(ctx, "failed to take document number", err)
		}
	}
	if err := u.Repo.CreateTransaction(ctx, tx, t); err != nil {
		if isUnique(err) {
			return nil, err
		}
		return nil, internal(ctx, "failed to save cash transaction", err)
	}
	if err := u.Journals.Post(ctx, tx, entity.LedgerCashTransaction, t.ID); err != nil {
		return nil, err
	}
	notes := t.Description
	if notes == "" {
		notes = t.Payee
	}
	_, err = u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefCashTransaction, ID: t.ID, Number: t.Number,
		BusinessDate: day, UserID: t.CreatedBy, Notes: notes}, t.Postings())
	return t, err
}

func (u *Usecase) VoidTransaction(ctx context.Context, actor, id, reason string) (*entity.CashTransaction, error) {
	reason, err := reasonText(reason)
	if err != nil {
		return nil, err
	}
	if err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error { return u.VoidCash(ctx, tx, actor, id, reason) }); err != nil {
		return nil, err
	}
	return u.transaction(ctx, nil, id)
}

func (u *Usecase) BookCash(ctx context.Context, tx *gorm.DB, actor string, in entity.CashTransactionInput) (string, error) {
	t, err := u.post(ctx, tx, actor, in)
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

func (u *Usecase) VoidCash(ctx context.Context, tx *gorm.DB, actor, id, reason string) error {
	t, err := u.transaction(ctx, tx, id)
	if err != nil {
		return err
	}
	if t.Status != entity.CashTxPosted {
		return apperror.New(apperror.DocumentNotPosted, "already voided")
	}
	if err := u.CashBook.Reverse(ctx, tx, cashengine.Ref{Type: entity.RefCashTransaction, ID: t.ID, Number: t.Number,
		BusinessDate: clock.Today(), UserID: actorPtr(actor), Notes: "Batal: " + reason},
		entity.RefCashTransaction, t.ID); err != nil {
		return err
	}
	if err := u.Repo.VoidTransaction(ctx, tx, t.ID, actor, reason, clock.Now()); err != nil {
		return internal(ctx, "failed to void cash transaction", err)
	}
	return u.Journals.Reverse(ctx, tx, entity.LedgerCashTransaction, t.ID)
}

// --- Payment channels ---------------------------------------------------------------

func (u *Usecase) Channels(ctx context.Context) ([]entity.PaymentChannel, error) {
	out, err := u.Repo.ListChannels(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to list payment channels", err)
	}
	return out, nil
}

// SaveChannel edits a channel. Whether money clears later only changes for
// payments from now on; the fee estimate applies to what still waits too.
func (u *Usecase) SaveChannel(ctx context.Context, id string, in entity.PaymentChannel) (*entity.PaymentChannel, error) {
	missing := apperror.New(apperror.PaymentChannelNotFound, "payment channel not found")
	if !validID(id) {
		return nil, missing
	}
	c, err := u.Repo.GetChannel(ctx, nil, id)
	if err := found(ctx, err, missing, "failed to read payment channel"); err != nil {
		return nil, err
	}
	if c.Label, err = text("label", in.Label, 100); err != nil {
		return nil, err
	}
	if c.Label == "" {
		return nil, invalid("label", "required")
	}
	p := in.MdrPercent
	if p.IsNegative() || p.GreaterThan(decimal.NewFromInt(100)) || !p.Equal(p.Truncate(2)) {
		return nil, invalid("mdr_percent", "between 0 and 100, at most 2 decimals")
	}
	if in.MdrFlat.IsNegative() || !money.Valid(in.MdrFlat) {
		return nil, invalid("mdr_flat", "whole rupiah, not below 0")
	}
	c.RequiresClearing, c.MdrPercent, c.MdrFlat, c.CashAccountID = in.RequiresClearing, p, in.MdrFlat, nil
	if in.CashAccountID != nil && *in.CashAccountID != "" {
		a, err := u.account(ctx, nil, "cash_account_id", *in.CashAccountID)
		if err != nil {
			return nil, err
		}
		if !a.IsActive {
			return nil, invalid("cash_account_id", "switched off")
		}
		c.CashAccountID = &a.ID
	} else if !in.RequiresClearing {
		return nil, invalid("cash_account_id", "required when the money arrives at once")
	}
	if err := u.Repo.UpdateChannel(ctx, nil, c); err != nil {
		return nil, internal(ctx, "failed to save payment channel", err)
	}
	c, err = u.Repo.GetChannel(ctx, nil, id)
	if err != nil {
		return nil, internal(ctx, "failed to read payment channel", err)
	}
	return c, nil
}
