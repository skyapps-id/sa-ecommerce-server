// Package cash keeps cash & bank accounts (RFC 0012 §1–2): the minimal part
// purchasing pays from. Balances only move through the cash engine.
package cash

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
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
	"sa-ecommerce/server/internal/utils"
)

var _ usecase.CashUsecase = (*Usecase)(nil)

type Usecase struct {
	repo   repository.CashRepository
	engine *cashengine.Engine
	tm     usecase.TransactionManager
}

func NewUsecase(repo repository.CashRepository, engine *cashengine.Engine, tm usecase.TransactionManager) *Usecase {
	return &Usecase{repo: repo, engine: engine, tm: tm}
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func notFound() error { return apperror.New(apperror.CashAccountNotFound, "cash account not found") }

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

func (u *Usecase) Accounts(ctx context.Context, activeOnly bool) ([]entity.CashAccount, error) {
	out, err := u.repo.ListAccounts(ctx, activeOnly)
	if err != nil {
		return nil, internal(ctx, "failed to list cash accounts", err)
	}
	return out, nil
}

func text(field, s string, max int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if required && s == "" {
		return "", invalid(field, "required")
	}
	if utf8.RuneCountInString(s) > max {
		return "", invalid(field, "too long")
	}
	return s, nil
}

func (u *Usecase) SaveAccount(ctx context.Context, actor, id string, in entity.CashAccountInput) (*entity.CashAccount, error) {
	create := id == ""
	if !create && !validID(id) {
		return nil, notFound()
	}
	var err error
	a := entity.CashAccount{ID: id, Type: in.Type, BranchID: in.BranchID}
	if a.BranchID == "" && !branch.Company(ctx) || a.BranchID != "" && (!validID(a.BranchID) || !branch.Allows(ctx, a.BranchID)) {
		return nil, invalid("branch_id", "choose one of your branches")
	}
	if a.Code, err = text("code", strings.ToUpper(in.Code), 20, true); err != nil {
		return nil, err
	}
	if a.Name, err = text("name", in.Name, 100, true); err != nil {
		return nil, err
	}
	if !in.Type.Valid() {
		return nil, invalid("type", "cash, bank or ewallet")
	}
	if a.BankName, err = text("bank_name", in.BankName, 100, false); err != nil {
		return nil, err
	}
	if a.AccountNumber, err = text("account_number", in.AccountNumber, 50, false); err != nil {
		return nil, err
	}
	if a.AccountHolder, err = text("account_holder", in.AccountHolder, 100, false); err != nil {
		return nil, err
	}
	if create {
		if in.Opening.IsNegative() || !money.Valid(in.Opening) {
			return nil, invalid("opening_balance", "whole rupiah, not below 0")
		}
		a.ID = utils.NewID()
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if create {
			if err := u.repo.CreateAccount(ctx, tx, &a); err != nil {
				return u.saveErr(ctx, err)
			}
			if in.Opening.Sign() > 0 {
				var by *string
				if actor != "" {
					by = &actor
				}
				_, err := u.engine.Post(ctx, tx, cashengine.Ref{Type: entity.RefCashAccount, ID: a.ID, Number: a.Code,
					BusinessDate: clock.Today(), UserID: by, Notes: "Saldo awal"},
					[]cashengine.Posting{{AccountID: a.ID, Type: entity.CashOpening, Amount: in.Opening}})
				return err
			}
			return nil
		}
		cur, err := u.repo.GetAccount(ctx, tx, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return notFound()
		}
		if err != nil {
			return internal(ctx, "failed to read cash account", err)
		}
		if !owned(ctx, cur) {
			return notFound()
		}
		if cur.BranchID != a.BranchID && (cur.HasEntries || cur.IsSystem) {
			return invalid("branch_id", "cannot change once the account has entries")
		}
		if cur.Type != a.Type && (cur.HasEntries || cur.IsSystem) {
			return invalid("type", "cannot change once the account has entries, nor on a branch's own account")
		}
		if cur.IsSystem && cur.Code != a.Code {
			return invalid("code", "a branch's own account keeps its code")
		}
		if err := u.repo.UpdateAccount(ctx, tx, &a); err != nil {
			return u.saveErr(ctx, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.get(ctx, a.ID)
}

func (u *Usecase) saveErr(ctx context.Context, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return apperror.New(apperror.CashAccountCodeTaken, "another account has this code").
			WithDetails(map[string]string{"code": "taken"})
	}
	return internal(ctx, "failed to save cash account", err)
}

func (u *Usecase) get(ctx context.Context, id string) (*entity.CashAccount, error) {
	a, err := u.repo.GetAccount(ctx, nil, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read cash account", err)
	}
	if !owned(ctx, a) {
		return nil, notFound()
	}
	return a, nil
}

// owned is false for the company's account seen from one branch: it may be paid
// from, but its book is not theirs.
func owned(ctx context.Context, a *entity.CashAccount) bool {
	return a.BranchID != "" || branch.Company(ctx)
}

// SetAccountActive switches an account off only when its balance is 0.
func (u *Usecase) SetAccountActive(ctx context.Context, id string, active bool) (*entity.CashAccount, error) {
	if !validID(id) {
		return nil, notFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		locked, err := u.repo.LockAccounts(ctx, tx, []string{id})
		if err != nil {
			return internal(ctx, "failed to lock cash account", err)
		}
		a, ok := locked[id]
		if !ok || !owned(ctx, a) {
			return notFound()
		}
		if !active && !a.Balance.IsZero() {
			return apperror.New(apperror.CashAccountInUse, "the account still holds money").
				WithDetails(map[string]string{"balance": money.String(a.Balance)})
		}
		if !active && a.IsSystem {
			return apperror.New(apperror.CashAccountInUse, "a branch's own cash account stays on")
		}
		return u.repo.SetAccountActive(ctx, tx, id, active)
	})
	if err != nil {
		return nil, err
	}
	return u.get(ctx, id)
}

func (u *Usecase) Entries(ctx context.Context, f entity.CashEntryFilter) (*entity.CashEntryList, error) {
	if !validID(f.AccountID) {
		return nil, notFound()
	}
	if _, err := u.get(ctx, f.AccountID); err != nil {
		return nil, err
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 50
	}
	out, err := u.repo.Entries(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list cash entries", err)
	}
	return out, nil
}
