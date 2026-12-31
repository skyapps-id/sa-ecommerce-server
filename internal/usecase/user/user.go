// Package user manages the dashboard's users and their roles (RFC 0021).
package user

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/password"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/auth"
)

var _ usecase.UserUsecase = (*Usecase)(nil)

const maxRoleName = 40

type Usecase struct {
	admins   repository.AdminRepository
	roles    repository.RoleRepository
	sessions repository.SessionRepository
	branches repository.BranchRepository
	tm       usecase.TransactionManager
}

func NewUsecase(admins repository.AdminRepository, roles repository.RoleRepository, sessions repository.SessionRepository,
	branches repository.BranchRepository, tm usecase.TransactionManager) *Usecase {
	return &Usecase{admins: admins, roles: roles, sessions: sessions, branches: branches, tm: tm}
}

func (u *Usecase) List(ctx context.Context, f entity.AdminFilter) ([]entity.Admin, bool, error) {
	f.Page = max(f.Page, 1)
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Query = strings.TrimSpace(f.Query); utf8.RuneCountInString(f.Query) > 100 {
		return nil, false, invalid("q", "at most 100 characters")
	}
	if slices.ContainsFunc(f.Roles, func(id string) bool { return uuid.Validate(id) != nil }) {
		return nil, false, invalid("role", "unknown role")
	}
	rows, more, err := u.admins.List(ctx, f)
	return rows, more, wrap(ctx, "failed to list users", err)
}

func (u *Usecase) Get(ctx context.Context, id string) (*entity.Admin, error) {
	a, err := u.find(ctx, nil, id)
	return a, wrap(ctx, "failed to load user", err)
}

func (u *Usecase) find(ctx context.Context, tx *gorm.DB, id string) (*entity.Admin, error) {
	if uuid.Validate(id) != nil {
		return nil, apperror.New(apperror.UserNotFound, "user not found")
	}
	a, err := u.admins.FindByID(ctx, id, tx)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.New(apperror.UserNotFound, "user not found")
	}
	return a, err
}

// change runs fn alone among all changes to users and roles. The actor is read
// inside the lock: someone may just have taken their rights away.
func (u *Usecase) change(ctx context.Context, actorID, perm string, fn func(tx *gorm.DB, actor *entity.Admin) error) error {
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.roles.Lock(ctx, tx); err != nil {
			return err
		}
		actor, err := u.admins.FindByID(ctx, actorID, tx)
		if err != nil {
			return err
		}
		if !actor.IsActive || !actor.Can(perm) {
			return apperror.New(apperror.Forbidden, "not allowed")
		}
		return fn(tx, actor)
	})
}

func (u *Usecase) Create(ctx context.Context, actorID string, in usecase.UserInput) (*entity.Admin, error) {
	a, err := auth.NewAdmin(in.Email, in.Name, in.Password)
	if err != nil {
		return nil, wrap(ctx, "failed to add user", err)
	}
	a.IsActive, a.AllBranches, a.BranchIDs = in.IsActive, in.AllBranches, in.BranchIDs
	err = u.change(ctx, actorID, entity.PermUserManage, func(tx *gorm.DB, actor *entity.Admin) error {
		if a.Role, err = u.grantable(ctx, tx, actor, in.RoleID); err != nil {
			return err
		}
		if err := u.checkBranches(ctx, a); err != nil {
			return err
		}
		if err := u.admins.Create(ctx, tx, a); err != nil {
			return auth.AdminSaveError(ctx, err)
		}
		return nil
	})
	if err != nil {
		return nil, wrap(ctx, "failed to add user", err)
	}
	return u.Get(ctx, a.ID)
}

// grantable finds a role the actor may give.
func (u *Usecase) grantable(ctx context.Context, tx *gorm.DB, actor *entity.Admin, id string) (*entity.Role, error) {
	r, err := u.findRole(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if !actor.Covers(r) {
		return nil, errTooHigh()
	}
	return r, nil
}

func (u *Usecase) Update(ctx context.Context, actorID, id string, in usecase.UserInput) (*entity.Admin, error) {
	err := u.change(ctx, actorID, entity.PermUserManage, func(tx *gorm.DB, actor *entity.Admin) error {
		a, err := u.find(ctx, tx, id)
		if err != nil {
			return err
		}
		if !actor.Covers(a.Role) {
			return errTooHigh()
		}
		newRole := a.Role == nil || a.Role.ID != in.RoleID
		owner := a.Role != nil && a.Role.IsOwner()
		// So an active owner always remains: the one making the change.
		if a.ID == actor.ID && (newRole || !in.IsActive || !owner && !in.AllBranches) {
			return apperror.New(apperror.OwnAccount, "you cannot change your own role or branches, or switch yourself off")
		}
		if err := auth.CleanAdmin(a, in.Email, in.Name); err != nil {
			return err
		}
		if newRole {
			if a.Role, err = u.grantable(ctx, tx, actor, in.RoleID); err != nil {
				return err
			}
		}
		a.IsActive, a.AllBranches, a.BranchIDs = in.IsActive, in.AllBranches, in.BranchIDs
		if err := u.checkBranches(ctx, a); err != nil {
			return err
		}
		if err := u.admins.Update(ctx, tx, a); err != nil {
			return auth.AdminSaveError(ctx, err)
		}
		if a.IsActive {
			return nil
		}
		return u.sessions.DeleteBySubject(ctx, tx, entity.SubjectAdmin, a.ID, "")
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save user", err)
	}
	return u.Get(ctx, id)
}

// checkBranches keeps to branches that exist; only someone who reaches all of
// them gets here (RFC 0027 §6).
func (u *Usecase) checkBranches(ctx context.Context, a *entity.Admin) error {
	if a.Role.IsOwner() {
		a.AllBranches = true
	}
	if a.AllBranches {
		a.BranchIDs = nil
		return nil
	}
	all, err := u.branches.List(ctx)
	if err != nil {
		return err
	}
	for i, id := range a.BranchIDs {
		if slices.Contains(a.BranchIDs[:i], id) || !slices.ContainsFunc(all, func(b entity.Branch) bool { return b.ID == id }) {
			return invalid("branch_ids", "unknown branch, or listed twice")
		}
	}
	return nil
}

func (u *Usecase) SetPassword(ctx context.Context, actorID, id, pw string) error {
	if err := auth.CheckPassword("password", pw); err != nil {
		return err
	}
	hash, err := password.Hash(pw)
	if err != nil {
		return wrap(ctx, "failed to hash password", err)
	}
	return wrap(ctx, "failed to set password", u.change(ctx, actorID, entity.PermUserManage, func(tx *gorm.DB, actor *entity.Admin) error {
		a, err := u.find(ctx, tx, id)
		if err != nil {
			return err
		}
		// Their own needs the current one: see AuthUsecase.ChangeAdminPassword.
		if a.ID == actor.ID {
			return apperror.New(apperror.OwnAccount, "change your own password from your account menu")
		}
		if !actor.Covers(a.Role) {
			return errTooHigh()
		}
		if err := u.admins.UpdatePassword(ctx, tx, a.ID, hash); err != nil {
			return err
		}
		return u.sessions.DeleteBySubject(ctx, tx, entity.SubjectAdmin, a.ID, "")
	}))
}

// wrap logs and hides what is not a business answer.
func wrap(ctx context.Context, msg string, err error) error {
	var appErr *apperror.AppError
	if err == nil || errors.As(err, &appErr) {
		return err
	}
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func errTooHigh() error {
	return apperror.New(apperror.PrivilegeTooHigh, "this takes permissions you do not have")
}

func isUnique(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}
