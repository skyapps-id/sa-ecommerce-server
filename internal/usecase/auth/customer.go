package auth

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/disposable"
	"sa-ecommerce/server/internal/pkg/password"
)

func (u *Usecase) CustomerRegister(ctx context.Context, in entity.Customer, pw string, client entity.Client) (*entity.Customer, *entity.SessionToken, error) {
	ipKey := "ip:" + client.IP
	if blocked, wait := u.limits.RegisterPerIP.Blocked(ipKey); blocked {
		return nil, nil, errTooMany(wait)
	}
	u.limits.RegisterPerIP.Hit(ipKey)

	name, err := CleanName(in.Name)
	if err != nil {
		return nil, nil, err
	}
	email, ok := contact.NormalizeEmail(in.Email)
	if !ok {
		return nil, nil, invalid("email", "must be an email address")
	}
	if disposable.Email(email) {
		return nil, nil, invalid("email", "disposable")
	}
	phone, err := CleanPhone("phone", in.Phone)
	if err != nil {
		return nil, nil, err
	}
	if err := CheckPassword("password", pw); err != nil {
		return nil, nil, err
	}
	if known, err := u.customers.FindByEmail(ctx, email); err == nil {
		if known.HasPassword() {
			return nil, nil, errEmailTaken()
		}
		return nil, nil, u.sendSetup(ctx, known, client)
	} else if !notFound(err) {
		return nil, nil, internal(ctx, "failed to check email", err)
	}

	hash, err := password.Hash(pw)
	if err != nil {
		return nil, nil, internal(ctx, "failed to hash password", err)
	}
	c := &entity.Customer{Email: email, Name: name, Phone: phone, PasswordHash: hash, CreditAllowed: true}
	var tok *entity.SessionToken
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		claimed, err := u.claim(ctx, tx, c)
		if err != nil {
			return err
		}
		if !claimed {
			if err := u.customers.Create(ctx, tx, c); err != nil {
				return err
			}
		}
		if tok, err = u.newSession(ctx, tx, entity.SubjectCustomer, c.ID, u.ttl.Customer, client); err != nil {
			return err
		}
		return u.sendLink(ctx, tx, c, entity.LinkVerifyEmail, client.Locale)
	})
	if err != nil {
		if isUniqueViolation(err, "uq_customers_email") {
			return nil, nil, errEmailTaken()
		}
		return nil, nil, internal(ctx, "failed to register customer", err)
	}
	return c, tok, nil
}

// claim gives c the account a store began for this phone, with its points and
// purchases. Nobody proves the phone is theirs, so what the store wrote is not
// shown to them: their own name replaces it and the store's goes to the notes
// (RFC 0015 L9).
func (u *Usecase) claim(ctx context.Context, tx *gorm.DB, c *entity.Customer) (bool, error) {
	if c.Phone == nil {
		return false, nil
	}
	old, err := u.customers.Unclaimed(ctx, tx, *c.Phone)
	if notFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	old.Email, old.PasswordHash, old.Phone = c.Email, c.PasswordHash, c.Phone
	if old.Name != c.Name {
		old.Notes = strings.TrimSpace(old.Notes + "\nNama di toko: " + old.Name)
		old.Name = c.Name
	}
	*c = *old
	return true, u.customers.Claim(ctx, tx, c)
}

// sendSetup lets whoever reads the email a store wrote down finish that
// account: the link sets its password. It always gives an error to answer with.
func (u *Usecase) sendSetup(ctx context.Context, c *entity.Customer, client entity.Client) error {
	if err := u.mayEmail(entity.LinkResetPassword, c.Email, client.IP); err != nil {
		return err
	}
	if err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		return u.sendLink(ctx, tx, c, entity.LinkResetPassword, client.Locale)
	}); err != nil {
		return internal(ctx, "failed to send link", err)
	}
	return apperror.New(apperror.AccountSetupSent, "a link to finish the account was sent to this email")
}

func (u *Usecase) CustomerAuthenticate(ctx context.Context, raw string) (*entity.Authenticated[entity.Customer], error) {
	s, renewed, err := u.session(ctx, raw, entity.SubjectCustomer, u.ttl.Customer)
	if err != nil {
		return nil, err
	}
	c, err := u.customers.FindByID(ctx, s.SubjectID)
	if notFound(err) {
		return nil, errUnauthorized()
	}
	if err != nil {
		return nil, internal(ctx, "failed to load customer", err)
	}
	return &entity.Authenticated[entity.Customer]{Subject: c, Session: s, Renewed: renewed}, nil
}
