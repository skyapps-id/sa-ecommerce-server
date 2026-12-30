package account

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/usecase/auth"
)

// Bank accounts refunds go to (RFC 0019).

func errBankAccountNotFound() error {
	return apperror.New(apperror.BankAccountNotFound, "bank account not found")
}

func (u *Usecase) ListBankAccounts(ctx context.Context, customerID string) ([]entity.BankAccount, error) {
	out, err := u.banks.List(ctx, nil, customerID)
	if err != nil {
		return nil, internal(ctx, "failed to list bank accounts", err)
	}
	return out, nil
}

func (u *Usecase) FindBankAccount(ctx context.Context, customerID, id string) (*entity.BankAccount, error) {
	list, err := u.ListBankAccounts(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if i := indexOf(list, id); i >= 0 {
		return &list[i], nil
	}
	return nil, errBankAccountNotFound()
}

func (u *Usecase) DefaultBankAccount(ctx context.Context, tx *gorm.DB, customerID string) (*entity.BankAccount, error) {
	list, err := u.banks.List(ctx, tx, customerID)
	if err != nil {
		return nil, internal(ctx, "failed to read bank accounts", err)
	}
	if len(list) == 0 || !list[0].IsDefault {
		return nil, nil
	}
	return &list[0], nil
}

func indexOf(list []entity.BankAccount, id string) int {
	return slices.IndexFunc(list, func(a entity.BankAccount) bool { return a.ID == id })
}

func sameBankAccount(list []entity.BankAccount, a *entity.BankAccount) int {
	return slices.IndexFunc(list, func(x entity.BankAccount) bool {
		return x.BankCode == a.BankCode && x.AccountNumber == a.AccountNumber
	})
}

// SaveBankAccount adds one (no ID) or changes it. The first is the default; the
// default is replaced by choosing another, never unset.
func (u *Usecase) SaveBankAccount(ctx context.Context, customerID string, in entity.BankAccount) (*entity.BankAccount, error) {
	a, err := u.CheckBankAccount(in)
	if err != nil {
		return nil, err
	}
	a.ID, a.CustomerID, a.IsDefault = in.ID, customerID, in.IsDefault
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.customers.LockForUpdate(ctx, tx, customerID); err != nil {
			return err
		}
		list, err := u.banks.List(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if i := sameBankAccount(list, &a); i >= 0 && list[i].ID != a.ID {
			return apperror.New(apperror.BankAccountExists, "this bank account is saved already")
		}
		if in.ID == "" {
			if len(list) >= entity.MaxBankAccounts {
				return apperror.New(apperror.BankAccountLimitReached, fmt.Sprintf("at most %d bank accounts", entity.MaxBankAccounts))
			}
			a.IsDefault = a.IsDefault || len(list) == 0
		} else {
			i := indexOf(list, in.ID)
			if i < 0 {
				return errBankAccountNotFound()
			}
			a.IsDefault = a.IsDefault || list[i].IsDefault
		}
		if a.IsDefault {
			if err := u.banks.ClearDefault(ctx, tx, customerID); err != nil {
				return err
			}
		}
		if in.ID == "" {
			return u.banks.Create(ctx, tx, &a)
		}
		return u.banks.Update(ctx, tx, &a)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save bank account", err)
	}
	return u.FindBankAccount(ctx, customerID, a.ID)
}

func (u *Usecase) DeleteBankAccount(ctx context.Context, customerID, id string) error {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.customers.LockForUpdate(ctx, tx, customerID); err != nil {
			return err
		}
		list, err := u.banks.List(ctx, tx, customerID)
		if err != nil {
			return err
		}
		i := indexOf(list, id)
		if i < 0 {
			return errBankAccountNotFound()
		}
		if err := u.banks.Delete(ctx, tx, customerID, id); err != nil {
			return err
		}
		if rest := slices.Delete(list, i, i+1); i == 0 && len(rest) > 0 {
			// The default is listed first; the newest of the others takes over.
			return u.banks.SetDefault(ctx, tx, customerID, rest[0].ID)
		}
		return nil
	})
	return wrap(ctx, "failed to delete bank account", err)
}

// CheckBankAccount cleans what was typed and fills in the bank's name.
func (u *Usecase) CheckBankAccount(in entity.BankAccount) (entity.BankAccount, error) {
	bank, ok := entity.FindBank(strings.TrimSpace(in.BankCode))
	if !ok {
		return in, invalid("bank_code", "choose a bank")
	}
	number := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' || r == '.' {
			return -1
		}
		return r
	}, in.AccountNumber)
	if len(number) < 6 || len(number) > 20 || strings.Trim(number, "0123456789") != "" {
		return in, invalid("account_number", "6 to 20 digits")
	}
	holder := strings.ToUpper(strings.Join(strings.Fields(in.AccountHolder), " "))
	if n := utf8.RuneCountInString(holder); n < 2 || n > auth.MaxNameLen {
		return in, invalid("account_holder", fmt.Sprintf("required, at most %d characters", auth.MaxNameLen))
	}
	return entity.BankAccount{BankCode: bank.Code, BankName: bank.Name, AccountNumber: number, AccountHolder: holder}, nil
}
