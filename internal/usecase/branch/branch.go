// Package branch keeps the branches orders ship from (RFC 0027 §5).
package branch

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

var _ usecase.BranchUsecase = (*Usecase)(nil)

type Usecase struct {
	repo repository.BranchRepository
	tm   usecase.TransactionManager
}

func NewUsecase(repo repository.BranchRepository, tm usecase.TransactionManager) *Usecase {
	return &Usecase{repo: repo, tm: tm}
}

func (u *Usecase) List(ctx context.Context) ([]entity.Branch, error) {
	out, err := u.repo.List(ctx)
	return out, wrap(ctx, "failed to list branches", err)
}

func (u *Usecase) Get(ctx context.Context, id string) (*entity.Branch, error) {
	b, err := u.find(ctx, nil, id)
	return b, wrap(ctx, "failed to read branch", err)
}

func (u *Usecase) find(ctx context.Context, tx *gorm.DB, id string) (*entity.Branch, error) {
	if uuid.Validate(id) != nil {
		return nil, apperror.New(apperror.BranchNotFound, "branch not found")
	}
	b, err := u.repo.Get(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.New(apperror.BranchNotFound, "branch not found")
	}
	return b, err
}

func (u *Usecase) Places(ctx context.Context, customerID string, productIDs []string) (map[string][]string, error) {
	if len(productIDs) == 0 {
		return nil, nil
	}
	branches, err := u.repo.Shippers(ctx, nil, nil)
	if err != nil {
		return nil, wrap(ctx, "failed to list branches", err)
	}
	if len(branches) < 2 {
		return nil, nil
	}
	var lat, lng *float64
	if customerID != "" {
		if lat, lng, err = u.repo.HomeOf(ctx, customerID); err != nil {
			return nil, wrap(ctx, "failed to read main address", err)
		}
	}
	entity.NearestFirst(branches, lat, lng)
	stocked, err := u.repo.Stocked(ctx, productIDs)
	if err != nil {
		return nil, wrap(ctx, "failed to read branch stock", err)
	}
	has := make(map[[2]string]bool, len(stocked))
	ids := map[string]bool{}
	for _, s := range stocked {
		has[[2]string{s.ProductID, s.BranchID}], has[[2]string{s.VariantID, s.BranchID}] = true, true
		ids[s.ProductID], ids[s.VariantID] = true, true
	}
	out := make(map[string][]string, len(ids))
	for id := range ids {
		for i := range branches {
			// Two branches in one city are one place to a shopper.
			if p := branches[i].Place(); has[[2]string{id, branches[i].ID}] && !slices.Contains(out[id], p) {
				out[id] = append(out[id], p)
			}
		}
	}
	return out, nil
}

func (u *Usecase) AllPlaces(ctx context.Context) ([]string, error) {
	branches, err := u.repo.Shippers(ctx, nil, nil)
	if err != nil {
		return nil, wrap(ctx, "failed to list branches", err)
	}
	out := make([]string, len(branches))
	for i := range branches {
		out[i] = branches[i].Place()
	}
	slices.Sort(out)
	if out = slices.Compact(out); len(out) < 2 {
		return nil, nil
	}
	return out, nil
}

var codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,15}$`)

func (u *Usecase) Save(ctx context.Context, id string, in entity.Branch) (*entity.Branch, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name, in.City, in.Phone = strings.TrimSpace(in.Name), strings.TrimSpace(in.City), strings.TrimSpace(in.Phone)
	switch {
	case !codePattern.MatchString(in.Code):
		return nil, invalid("code", "1–16 letters, digits, - or _")
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 60:
		return nil, invalid("name", "1–60 characters")
	case utf8.RuneCountInString(in.City) > 40:
		return nil, invalid("city", "at most 40 characters")
	}
	if in.Phone != "" {
		p, ok := contact.NormalizePhone(in.Phone)
		if !ok {
			return nil, invalid("phone", "8 to 15 digits, may start with +")
		}
		in.Phone = p
	}
	in.ID = id
	if id == "" {
		in.ID = utils.NewID()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if id != "" {
			if _, err := u.find(ctx, tx, id); err != nil {
				return err
			}
		}
		taken, err := u.repo.CodeTaken(ctx, tx, in.Code, id)
		if err != nil {
			return err
		}
		if taken {
			return apperror.New(apperror.BranchCodeTaken, "another branch uses this code").WithDetails(map[string]string{"code": "taken"})
		}
		if id == "" {
			return u.repo.Create(ctx, tx, &in)
		}
		return u.repo.Update(ctx, tx, &in)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save branch", err)
	}
	return u.Get(ctx, in.ID)
}

// SetActive opens a branch to shoppers once it can ship, and closes it only
// when nothing is left to do there.
func (u *Usecase) SetActive(ctx context.Context, id string, active bool) (*entity.Branch, error) {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		b, err := u.find(ctx, tx, id)
		if err != nil || b.IsActive == active {
			return err
		}
		if active {
			missing := map[string]string{}
			if b.Latitude == nil {
				missing["origin"] = "set the address and its pin"
			}
			if b.OnlineWarehouse == "" {
				missing["warehouse"] = "choose the warehouse online orders ship from"
			}
			if len(missing) > 0 {
				return apperror.New(apperror.BranchNotReady, "the branch cannot ship yet").WithDetails(missing)
			}
			return u.repo.SetActive(ctx, tx, id, true)
		}
		if b.IsHQ {
			return apperror.New(apperror.BranchInUse, "the head office stays on")
		}
		use, err := u.repo.Use(ctx, tx, id)
		if err != nil {
			return err
		}
		left := map[string]string{}
		for name, still := range map[string]bool{"stock": use.Stock, "orders": use.Orders, "trips": use.Trips} {
			if still {
				left[name] = "not finished"
			}
		}
		if len(left) > 0 {
			return apperror.New(apperror.BranchInUse, "the branch still has stock, orders or trips").WithDetails(left)
		}
		return u.repo.SetActive(ctx, tx, id, false)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to update branch", err)
	}
	return u.Get(ctx, id)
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
