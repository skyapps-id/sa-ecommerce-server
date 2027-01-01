// Package transfer keeps which of the store's bank accounts shoppers may send
// money to (RFC 0030).
package transfer

import (
	"context"
	"slices"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

const settingsKey = "bank_transfer"

// maxAccounts keeps the shopper's choice readable.
const maxAccounts = 10

var _ usecase.TransferUsecase = (*Usecase)(nil)

type Usecase struct {
	settings repository.SettingsRepository
	cash     repository.CashRepository
}

func NewUsecase(settings repository.SettingsRepository, cash repository.CashRepository) *Usecase {
	return &Usecase{settings: settings, cash: cash}
}

func (u *Usecase) Settings(ctx context.Context) (*entity.TransferSettings, []entity.CashAccount, error) {
	s := entity.TransferSettings{AccountIDs: []string{}}
	if _, err := u.settings.Get(ctx, settingsKey, &s); err != nil {
		return nil, nil, internal(ctx, "failed to read bank transfer settings", err)
	}
	all, err := u.cash.ListAccounts(ctx, false)
	if err != nil {
		return nil, nil, internal(ctx, "failed to list cash accounts", err)
	}
	banks := slices.DeleteFunc(all, func(a entity.CashAccount) bool { return a.Type != entity.CashTypeBank })
	return &s, banks, nil
}

func (u *Usecase) Save(ctx context.Context, in entity.TransferSettings) error {
	_, banks, err := u.Settings(ctx)
	if err != nil {
		return err
	}
	ids := []string{}
	for _, id := range in.AccountIDs {
		i := slices.IndexFunc(banks, func(a entity.CashAccount) bool { return a.ID == id })
		if i < 0 || !banks[i].TakesTransfers() {
			return invalid("account_ids", "an active bank account with its bank, number and holder filled in")
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) > maxAccounts {
		return invalid("account_ids", "at most 10")
	}
	if in.Enabled && len(ids) == 0 {
		return invalid("account_ids", "choose at least one account")
	}
	in.AccountIDs = ids
	if err := u.settings.Put(ctx, settingsKey, in); err != nil {
		return internal(ctx, "failed to save bank transfer settings", err)
	}
	return nil
}

func (u *Usecase) Accounts(ctx context.Context) ([]entity.CashAccount, error) {
	s, banks, err := u.Settings(ctx)
	if err != nil || !s.Enabled {
		return nil, err
	}
	out := []entity.CashAccount{}
	for _, id := range s.AccountIDs {
		for _, a := range banks {
			// One switched off since is no longer shown.
			if a.ID == id && a.TakesTransfers() {
				out = append(out, a)
			}
		}
	}
	return out, nil
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
