package auth

import (
	"context"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/password"
)

func (u *Usecase) AdminAuthenticate(ctx context.Context, raw string) (*entity.Authenticated[entity.Admin], error) {
	s, renewed, err := u.session(ctx, raw, entity.SubjectAdmin, u.ttl.Admin)
	if err != nil {
		return nil, err
	}
	a, err := u.admins.FindByID(ctx, s.SubjectID)
	if notFound(err) {
		return nil, errUnauthorized()
	}
	if err != nil {
		return nil, internal(ctx, "failed to load admin", err)
	}
	if !a.IsActive {
		return nil, errUnauthorized()
	}
	return &entity.Authenticated[entity.Admin]{Subject: a, Session: s, Renewed: renewed}, nil
}

// CreateAdmin is used by cmd/admin; there is no HTTP endpoint for it.
func (u *Usecase) CreateAdmin(ctx context.Context, email, name, pw string) (*entity.Admin, error) {
	e, ok := contact.NormalizeEmail(email)
	if !ok {
		return nil, invalid("email", "must be an email address")
	}
	n, err := CleanName(name)
	if err != nil {
		return nil, err
	}
	if err := CheckPassword("password", pw); err != nil {
		return nil, err
	}
	if _, err := u.admins.FindByEmail(ctx, e); err == nil {
		return nil, errEmailTaken()
	} else if !notFound(err) {
		return nil, internal(ctx, "failed to check email", err)
	}

	hash, err := password.Hash(pw)
	if err != nil {
		return nil, internal(ctx, "failed to hash password", err)
	}
	a := &entity.Admin{Email: e, Name: n, PasswordHash: hash, IsActive: true}
	if err := u.admins.Create(ctx, a); err != nil {
		if isUniqueViolation(err, "uq_admins_email") {
			return nil, errEmailTaken()
		}
		return nil, internal(ctx, "failed to create admin", err)
	}
	return a, nil
}
