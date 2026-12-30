package auth

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/password"
	"sa-ecommerce/server/internal/pkg/token"
)

// Links sent by email (RFC 0020): whoever opens one reads that address.

const (
	resetTTL  = time.Hour
	verifyTTL = 3 * 24 * time.Hour
)

func errLink() error {
	return apperror.New(apperror.LinkInvalid, "this link was used or has expired")
}

// sendLink queues an email with a new link for the customer's address.
func (u *Usecase) sendLink(ctx context.Context, tx *gorm.DB, c *entity.Customer, purpose entity.LinkPurpose, locale string) error {
	kind, ttl := entity.EmailVerify, verifyTTL
	if purpose == entity.LinkResetPassword {
		kind, ttl = entity.EmailResetPassword, resetTTL
	}
	l := &entity.CustomerLink{CustomerID: c.ID, Purpose: purpose, Email: c.Email, ExpiresAt: clock.Now().Add(ttl)}
	if err := u.links.Create(ctx, tx, l); err != nil {
		return err
	}
	return u.mail.Link(ctx, tx, kind, l, locale)
}

// mayEmail counts one more link to an address, whether or not it has an account.
func (u *Usecase) mayEmail(purpose entity.LinkPurpose, email, ip string) error {
	key, ipKey := string(purpose)+":"+email, "ip:"+ip
	if blocked, wait := u.limits.LinkPerEmail.Blocked(key); blocked {
		return errTooMany(wait)
	}
	if blocked, wait := u.limits.LinkPerIP.Blocked(ipKey); blocked {
		return errTooMany(wait)
	}
	u.limits.LinkPerEmail.Hit(key)
	u.limits.LinkPerIP.Hit(ipKey)
	return nil
}

func (u *Usecase) ForgotPassword(ctx context.Context, email string, client entity.Client) error {
	e, ok := contact.NormalizeEmail(email)
	if !ok {
		return invalid("email", "must be an email address")
	}
	if err := u.mayEmail(entity.LinkResetPassword, e, client.IP); err != nil {
		return err
	}
	c, err := u.customers.FindByEmail(ctx, e)
	if notFound(err) {
		return nil
	}
	if err != nil {
		return internal(ctx, "failed to load customer", err)
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		return u.sendLink(ctx, tx, c, entity.LinkResetPassword, client.Locale)
	})
	if err != nil {
		return internal(ctx, "failed to send link", err)
	}
	return nil
}

// link reads the row behind a link of ours; it may be used or expired.
func (u *Usecase) link(ctx context.Context, purpose entity.LinkPurpose, raw string) (*entity.CustomerLink, error) {
	id, ok := token.Open(u.secret, string(purpose), raw)
	if !ok {
		return nil, errLink()
	}
	l, err := u.links.Find(ctx, id)
	if notFound(err) {
		return nil, errLink()
	}
	if err != nil {
		return nil, internal(ctx, "failed to load link", err)
	}
	return l, nil
}

func (u *Usecase) ResetPassword(ctx context.Context, raw, pw string) error {
	if err := CheckPassword("password", pw); err != nil {
		return err
	}
	l, err := u.link(ctx, entity.LinkResetPassword, raw)
	if err != nil {
		return err
	}
	now := clock.Now()
	if l.UsedAt != nil || !now.Before(l.ExpiresAt) {
		return errLink() // Before the slow hash.
	}
	hash, err := password.Hash(pw)
	if err != nil {
		return internal(ctx, "failed to hash password", err)
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		ok, err := u.links.Use(ctx, tx, l.ID, now)
		if err != nil {
			return err
		}
		if !ok {
			return errLink()
		}
		// Older emails must not open the account again.
		if err := u.links.UseAll(ctx, tx, l.CustomerID, entity.LinkResetPassword, now); err != nil {
			return err
		}
		if err := u.customers.UpdatePassword(ctx, tx, l.CustomerID, hash); err != nil {
			return err
		}
		if err := u.customers.SetEmailVerified(ctx, tx, l.CustomerID, l.Email, now); err != nil {
			return err
		}
		return u.sessions.DeleteBySubject(ctx, tx, entity.SubjectCustomer, l.CustomerID, "")
	})
	var ae *apperror.AppError
	if errors.As(err, &ae) {
		return err
	}
	if err != nil {
		return internal(ctx, "failed to reset password", err)
	}
	// They forgot it by trying: let them in with the new one.
	u.limits.LoginPerEmail.Reset("customer:" + l.Email)
	return nil
}

func (u *Usecase) SendVerification(ctx context.Context, customerID string, client entity.Client) error {
	c, err := u.customers.FindByID(ctx, customerID)
	if err != nil {
		return internal(ctx, "failed to load customer", err)
	}
	if c.EmailVerifiedAt != nil {
		return nil
	}
	if err := u.mayEmail(entity.LinkVerifyEmail, c.Email, client.IP); err != nil {
		return err
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		return u.sendLink(ctx, tx, c, entity.LinkVerifyEmail, client.Locale)
	})
	if err != nil {
		return internal(ctx, "failed to send link", err)
	}
	return nil
}

func (u *Usecase) VerifyEmail(ctx context.Context, raw string) error {
	l, err := u.link(ctx, entity.LinkVerifyEmail, raw)
	if err != nil {
		return err
	}
	c, err := u.customers.FindByID(ctx, l.CustomerID)
	if err != nil {
		return internal(ctx, "failed to load customer", err)
	}
	if c.Email == l.Email && c.EmailVerifiedAt != nil {
		return nil // Opened twice, or an older email after a newer one.
	}
	now := clock.Now()
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		ok, err := u.links.Use(ctx, tx, l.ID, now)
		if err != nil {
			return err
		}
		if !ok || c.Email != l.Email {
			return errLink()
		}
		return u.customers.SetEmailVerified(ctx, tx, c.ID, l.Email, now)
	})
	var ae *apperror.AppError
	if err != nil && !errors.As(err, &ae) {
		return internal(ctx, "failed to verify email", err)
	}
	return err
}
