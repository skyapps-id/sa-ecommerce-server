// Package account is the signed-in customer's profile, password and saved
// addresses (RFC 0006).
package account

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/password"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/auth"
)

var _ usecase.AccountUsecase = (*Usecase)(nil)

type Usecase struct {
	customers repository.CustomerRepository
	addresses repository.AddressRepository
	regions   repository.RegionRepository
	sessions  repository.SessionRepository
	banks     repository.BankAccountRepository
	tm        usecase.TransactionManager
}

func NewUsecase(customers repository.CustomerRepository, addresses repository.AddressRepository,
	regions repository.RegionRepository, sessions repository.SessionRepository,
	banks repository.BankAccountRepository, tm usecase.TransactionManager) *Usecase {
	return &Usecase{customers: customers, addresses: addresses, regions: regions, sessions: sessions, banks: banks, tm: tm}
}

func (u *Usecase) Get(ctx context.Context, customerID string) (*entity.Customer, error) {
	c, err := u.customers.FindByID(ctx, customerID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.New(apperror.Unauthorized, "sign in required")
	}
	if err != nil {
		return nil, internal(ctx, "failed to load customer", err)
	}
	return c, nil
}

func (u *Usecase) UpdateProfile(ctx context.Context, customerID, name string, phone *string) (*entity.Customer, error) {
	c, err := u.Get(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if c.Name, err = auth.CleanName(name); err != nil {
		return nil, err
	}
	if c.Phone, err = auth.CleanPhone("phone", phone); err != nil {
		return nil, err
	}
	if err := u.customers.UpdateProfile(ctx, c); err != nil {
		return nil, internal(ctx, "failed to update profile", err)
	}
	return u.Get(ctx, customerID)
}

func (u *Usecase) ChangePassword(ctx context.Context, customerID, keepSessionID, current, next string) error {
	c, err := u.Get(ctx, customerID)
	if err != nil {
		return err
	}
	// Provider-only accounts (Google) have no password to confirm yet.
	if c.HasPassword() && password.Verify(current, c.PasswordHash) != nil {
		return invalid("current_password", "incorrect")
	}
	if err := auth.CheckPassword("new_password", next); err != nil {
		return err
	}
	hash, err := password.Hash(next)
	if err != nil {
		return internal(ctx, "failed to hash password", err)
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.customers.UpdatePassword(ctx, tx, customerID, hash); err != nil {
			return err
		}
		return u.sessions.DeleteBySubject(ctx, tx, entity.SubjectCustomer, customerID, keepSessionID)
	})
	if err != nil {
		return internal(ctx, "failed to change password", err)
	}
	return nil
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
