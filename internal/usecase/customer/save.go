package customer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/money"
)

func (u *Usecase) Pick(ctx context.Context, search string, page, limit int) ([]entity.CustomerBalance, bool, error) {
	tidy(&search, &page, &limit)
	rows, more, err := u.customers.Pick(ctx, search, page, limit)
	if err != nil {
		return nil, false, internal(ctx, "failed to find customers", err)
	}
	return rows, more, nil
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func clean(in entity.CustomerInput) (*entity.Customer, error) {
	c := &entity.Customer{CreditLimit: in.CreditLimit, CreditAllowed: in.CreditAllowed}
	for _, f := range []struct {
		dst        *string
		field, src string
		max        int
	}{{&c.Name, "name", in.Name, 100}, {&c.Address, "address", in.Address, 300}, {&c.Notes, "notes", in.Notes, 500}} {
		if *f.dst = strings.TrimSpace(f.src); utf8.RuneCountInString(*f.dst) > f.max {
			return nil, invalid(f.field, fmt.Sprintf("at most %d characters", f.max))
		}
	}
	if c.Name == "" {
		return nil, invalid("name", "required")
	}
	if strings.TrimSpace(in.Email) != "" {
		e, ok := contact.NormalizeEmail(in.Email)
		if !ok {
			return nil, invalid("email", "must be an email address")
		}
		c.Email = e
	}
	if strings.TrimSpace(in.Phone) != "" {
		p, ok := contact.NormalizePhone(in.Phone)
		if !ok {
			return nil, invalid("phone", "8 to 15 digits, may start with +")
		}
		c.Phone = &p
	}
	if c.CreditLimit != nil && (c.CreditLimit.IsNegative() || !money.Valid(*c.CreditLimit)) {
		return nil, invalid("credit_limit", "whole rupiah, not below 0")
	}
	return c, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (u *Usecase) Save(ctx context.Context, id string, in entity.CustomerInput) (*entity.CustomerBalance, error) {
	c, err := clean(in)
	if err != nil {
		return nil, err
	}
	var out *entity.CustomerBalance
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		cur := &entity.CustomerBalance{}
		if id != "" {
			if _, err := uuid.Parse(id); err != nil {
				return notFound()
			}
			if cur, err = u.customers.Balance(ctx, tx, id, true); errors.Is(err, gorm.ErrRecordNotFound) {
				return notFound()
			} else if err != nil {
				return err
			}
			c.ID = id
			if cur.HasPassword() {
				c.Name, c.Email, c.Phone = cur.Name, cur.Email, cur.Phone
			}
		}
		// Only what changes is looked for: two people may already share a phone.
		email, phone := c.Email, deref(c.Phone)
		if email == cur.Email {
			email = ""
		}
		if contact.PhoneKey(phone) == contact.PhoneKey(deref(cur.Phone)) {
			phone = ""
		}
		if email != "" || phone != "" {
			if x, err := u.customers.Same(ctx, tx, email, phone, id); err == nil {
				return apperror.New(apperror.CustomerExists, "another customer has this phone or email").
					WithDetails(map[string]string{"id": x.ID, "name": x.Name})
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if id == "" {
			err = u.customers.Create(ctx, tx, c)
		} else {
			err = u.customers.Update(ctx, tx, c)
		}
		if err != nil {
			return err
		}
		out, err = u.customers.Balance(ctx, tx, c.ID, false)
		return err
	})
	var known *apperror.AppError
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &known):
		return nil, err
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		// Added at the same moment somewhere else.
		return nil, apperror.New(apperror.CustomerExists, "another customer has this phone or email")
	case err != nil:
		return nil, internal(ctx, "failed to save customer", err)
	}
	return out, nil
}
