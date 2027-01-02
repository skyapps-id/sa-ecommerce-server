package auth

import (
	"context"

	"gorm.io/gorm"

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

// CreateAdmin is used by cmd/admin; dashboard users are added by usecase/user.
func (u *Usecase) CreateAdmin(ctx context.Context, email, name, pw string) (*entity.Admin, error) {
	return u.createAdmin(ctx, email, name, pw, entity.RoleOwner)
}

func (u *Usecase) CreateDemo(ctx context.Context, email, name, pw string) (*entity.Admin, error) {
	return u.createAdmin(ctx, email, name, pw, entity.RoleDemo)
}

func (u *Usecase) createAdmin(ctx context.Context, email, name, pw, role string) (*entity.Admin, error) {
	a, err := NewAdmin(email, name, pw)
	if err != nil {
		return nil, err
	}
	a.Role, a.AllBranches = &entity.Role{Code: role}, true
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error { return u.admins.Create(ctx, tx, a) })
	if err != nil {
		return nil, AdminSaveError(ctx, err)
	}
	return a, nil
}

// NewAdmin checks and cleans a new, active admin; the caller gives the role.
func NewAdmin(email, name, pw string) (*entity.Admin, error) {
	a := &entity.Admin{IsActive: true}
	if err := CleanAdmin(a, email, name); err != nil {
		return nil, err
	}
	if err := CheckPassword("password", pw); err != nil {
		return nil, err
	}
	hash, err := password.Hash(pw)
	if err != nil {
		return nil, err
	}
	a.PasswordHash = hash
	return a, nil
}

// CleanAdmin puts a cleaned email and name on a.
func CleanAdmin(a *entity.Admin, email, name string) error {
	e, ok := contact.NormalizeEmail(email)
	if !ok {
		return invalid("email", "must be an email address")
	}
	n, err := CleanName(name)
	if err != nil {
		return err
	}
	a.Email, a.Name = e, n
	return nil
}

// AdminSaveError tells a taken email from a failure.
func AdminSaveError(ctx context.Context, err error) error {
	if isUniqueViolation(err, "uq_admins_email") {
		return errEmailTaken()
	}
	return internal(ctx, "failed to save admin", err)
}

func (u *Usecase) CheckAdminPassword(ctx context.Context, adminID, password string) error {
	a, err := u.admins.FindByID(ctx, adminID)
	if err != nil {
		return internal(ctx, "failed to load admin", err)
	}
	return u.checkPassword(a, "password", password)
}

// checkPassword counts a wrong guess like one at the sign-in page.
func (u *Usecase) checkPassword(a *entity.Admin, field, password string) error {
	key := "admin:" + a.Email
	if blocked, wait := u.limits.LoginPerEmail.Blocked(key); blocked {
		return errTooMany(wait)
	}
	if !verify(password, a.PasswordHash) {
		u.limits.LoginPerEmail.Hit(key)
		return invalid(field, "incorrect")
	}
	return nil
}

func (u *Usecase) ChangeAdminPassword(ctx context.Context, adminID, keepSessionID, current, next string) error {
	a, err := u.admins.FindByID(ctx, adminID)
	if err != nil {
		return internal(ctx, "failed to load admin", err)
	}
	if err := u.checkPassword(a, "current_password", current); err != nil {
		return err
	}
	if err := CheckPassword("new_password", next); err != nil {
		return err
	}
	hash, err := password.Hash(next)
	if err != nil {
		return internal(ctx, "failed to hash password", err)
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.admins.UpdatePassword(ctx, tx, a.ID, hash); err != nil {
			return err
		}
		return u.sessions.DeleteBySubject(ctx, tx, entity.SubjectAdmin, a.ID, keepSessionID)
	})
	if err != nil {
		return internal(ctx, "failed to change password", err)
	}
	return nil
}
