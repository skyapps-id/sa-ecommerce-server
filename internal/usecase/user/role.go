package user

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
)

func (u *Usecase) Roles(ctx context.Context) ([]entity.Role, error) {
	out, err := u.roles.List(ctx)
	return out, wrap(ctx, "failed to list roles", err)
}

func (u *Usecase) Role(ctx context.Context, id string) (*entity.Role, error) {
	r, err := u.findRole(ctx, nil, id)
	return r, wrap(ctx, "failed to load role", err)
}

func (u *Usecase) findRole(ctx context.Context, tx *gorm.DB, id string) (*entity.Role, error) {
	if uuid.Validate(id) != nil {
		return nil, apperror.New(apperror.RoleNotFound, "role not found")
	}
	r, err := u.roles.Find(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.New(apperror.RoleNotFound, "role not found")
	}
	return r, err
}

func cleanRole(name string, permissions []string) (string, []string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxRoleName {
		return "", nil, invalid("name", "required, at most 40 characters")
	}
	all, unknown := entity.CompletePermissions(permissions)
	if unknown != "" {
		return "", nil, invalid("permissions", "unknown permission "+unknown)
	}
	if len(all) == 0 {
		return "", nil, invalid("permissions", "at least one")
	}
	return name, all, nil
}

func roleSaveError(err error) error {
	if isUnique(err, "uq_roles_name") {
		return apperror.New(apperror.RoleNameTaken, "another role has this name").WithDetails(map[string]string{"name": "taken"})
	}
	return err
}

func (u *Usecase) CreateRole(ctx context.Context, actorID, name string, permissions []string) (*entity.Role, error) {
	name, all, err := cleanRole(name, permissions)
	if err != nil {
		return nil, err
	}
	r := &entity.Role{Name: name, Permissions: all}
	err = u.change(ctx, actorID, entity.PermRoleManage, func(tx *gorm.DB, actor *entity.Admin) error {
		if !actor.Covers(r) {
			return errTooHigh()
		}
		return roleSaveError(u.roles.Create(ctx, tx, r))
	})
	if err != nil {
		return nil, wrap(ctx, "failed to add role", err)
	}
	return u.Role(ctx, r.ID)
}

func (u *Usecase) UpdateRole(ctx context.Context, actorID, id, name string, permissions []string) (*entity.Role, error) {
	name, all, err := cleanRole(name, permissions)
	if err != nil {
		return nil, err
	}
	err = u.change(ctx, actorID, entity.PermRoleManage, func(tx *gorm.DB, actor *entity.Admin) error {
		r, err := u.findRole(ctx, tx, id)
		if err != nil {
			return err
		}
		if r.IsOwner() || r.IsDemo() || r.Code != "" && r.Name != name {
			return apperror.New(apperror.RoleLocked, "a built-in role keeps its name, and Owner and Demo their permissions")
		}
		next := &entity.Role{ID: r.ID, Name: name, Permissions: all}
		if !actor.Covers(r) || !actor.Covers(next) {
			return errTooHigh()
		}
		return roleSaveError(u.roles.Update(ctx, tx, next))
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save role", err)
	}
	return u.Role(ctx, id)
}

func (u *Usecase) DeleteRole(ctx context.Context, actorID, id string) error {
	return wrap(ctx, "failed to delete role", u.change(ctx, actorID, entity.PermRoleManage, func(tx *gorm.DB, actor *entity.Admin) error {
		r, err := u.findRole(ctx, tx, id)
		if err != nil {
			return err
		}
		if r.Code != "" {
			return apperror.New(apperror.RoleLocked, "a built-in role cannot be deleted")
		}
		if !actor.Covers(r) {
			return errTooHigh()
		}
		if r.Users > 0 {
			return apperror.New(apperror.RoleInUse, "users have this role; give them another first")
		}
		return u.roles.Delete(ctx, tx, id)
	}))
}
