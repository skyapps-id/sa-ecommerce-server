package auth

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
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
	if _, err := u.customers.FindByEmail(ctx, email); err == nil {
		return nil, nil, errEmailTaken()
	} else if !notFound(err) {
		return nil, nil, internal(ctx, "failed to check email", err)
	}

	hash, err := password.Hash(pw)
	if err != nil {
		return nil, nil, internal(ctx, "failed to hash password", err)
	}
	c := &entity.Customer{Email: email, Name: name, Phone: phone, PasswordHash: hash}
	var tok *entity.SessionToken
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.customers.Create(ctx, tx, c); err != nil {
			return err
		}
		var err error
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
