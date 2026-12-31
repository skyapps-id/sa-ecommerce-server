// Package inventory serves the admin's stock module (RFC 0010 §12): stock
// per warehouse, the stock card, batches, warehouses and units.
package inventory

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

var _ usecase.InventoryUsecase = (*Usecase)(nil)

const (
	defaultLimit = 20
	maxLimit     = 100
	maxSearch    = 100
)

type Usecase struct {
	repo     repository.InventoryRepository
	branches repository.BranchRepository
	tm       usecase.TransactionManager
}

func NewUsecase(repo repository.InventoryRepository, branches repository.BranchRepository, tm usecase.TransactionManager) *Usecase {
	return &Usecase{repo: repo, branches: branches, tm: tm}
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

func search(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxSearch {
		s = string([]rune(s)[:maxSearch])
	}
	return s
}

func paging(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > maxLimit {
		limit = defaultLimit
	}
	return page, limit
}

func (u *Usecase) Stock(ctx context.Context, f entity.StockFilter) (*entity.StockList, error) {
	for _, l := range f.Levels {
		if !l.Valid() {
			return nil, invalid("level", "must be in, low or out")
		}
	}
	if f.Sort == "" {
		f.Sort = entity.StockSortName
	}
	if !f.Sort.Valid() {
		return nil, invalid("sort", "must be name, available or value")
	}
	for _, id := range f.WarehouseIDs {
		if !validID(id) {
			return nil, invalid("warehouse_id", "unknown warehouse")
		}
	}
	if f.CategoryID != "" && !validID(f.CategoryID) {
		return nil, invalid("category_id", "unknown category")
	}
	f.Search = search(f.Search)
	f.Page, f.Limit = paging(f.Page, f.Limit)
	out, err := u.repo.Stock(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list stock", err)
	}
	return out, nil
}

func (u *Usecase) Ledger(ctx context.Context, f entity.LedgerFilter) (*entity.Ledger, error) {
	if f.Type != "" && !f.Type.Valid() {
		return nil, invalid("type", "unknown movement type")
	}
	if f.VariantID != "" && !validID(f.VariantID) {
		return nil, invalid("variant_id", "unknown variant")
	}
	if f.WarehouseID != "" && !validID(f.WarehouseID) {
		return nil, invalid("warehouse_id", "unknown warehouse")
	}
	if f.From != nil && f.To != nil && f.To.Before(*f.From) {
		return nil, invalid("to", "must not be before from")
	}
	f.Search = search(f.Search)
	f.Page, f.Limit = paging(f.Page, f.Limit)
	out, err := u.repo.Ledger(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list stock movements", err)
	}
	return out, nil
}

func (u *Usecase) Batches(ctx context.Context, variantID string) ([]entity.BatchRow, error) {
	if !validID(variantID) {
		return nil, apperror.New(apperror.VariantNotFound, "variant not found")
	}
	out, err := u.repo.Batches(ctx, variantID)
	if err != nil {
		return nil, internal(ctx, "failed to list batches", err)
	}
	return out, nil
}

// --- Warehouses -----------------------------------------------------------------

var codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,15}$`)

func errWarehouseNotFound() error {
	return apperror.New(apperror.WarehouseNotFound, "warehouse not found")
}

func (u *Usecase) Warehouses(ctx context.Context, all bool) ([]entity.Warehouse, error) {
	out, err := u.repo.Warehouses(ctx, all)
	if err != nil {
		return nil, internal(ctx, "failed to list warehouses", err)
	}
	return out, nil
}

func (u *Usecase) warehouse(ctx context.Context, id string) (*entity.Warehouse, error) {
	w, err := u.repo.Warehouse(ctx, nil, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errWarehouseNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read warehouse", err)
	}
	return w, nil
}

func (u *Usecase) lockWarehouse(ctx context.Context, tx *gorm.DB, id string) (*entity.Warehouse, error) {
	if !validID(id) {
		return nil, errWarehouseNotFound()
	}
	w, err := u.repo.Warehouse(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errWarehouseNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read warehouse", err)
	}
	return w, nil
}

func (u *Usecase) SaveWarehouse(ctx context.Context, id string, in entity.Warehouse) (*entity.Warehouse, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	in.Address = strings.TrimSpace(in.Address)
	if !codePattern.MatchString(in.Code) {
		return nil, invalid("code", "1–16 letters, digits, - or _")
	}
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		return nil, invalid("name", "1–100 characters")
	}
	if utf8.RuneCountInString(in.Address) > 500 {
		return nil, invalid("address", "at most 500 characters")
	}
	if id == "" {
		in.ID, in.IsActive = utils.NewID(), true
	} else {
		in.ID = id
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.placeWarehouse(ctx, tx, id, &in); err != nil {
			return err
		}
		taken, err := u.repo.WarehouseCodeTaken(ctx, tx, in.Code, id)
		if err != nil {
			return internal(ctx, "failed to check warehouse code", err)
		}
		if taken {
			return apperror.New(apperror.WarehouseCodeTaken, "another warehouse uses this code").
				WithDetails(map[string]string{"code": in.Code})
		}
		if id == "" {
			err = u.repo.CreateWarehouse(ctx, tx, &in)
		} else {
			err = u.repo.UpdateWarehouse(ctx, tx, &in)
		}
		if err != nil {
			return internal(ctx, "failed to save warehouse", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.warehouse(ctx, in.ID)
}

// placeWarehouse puts a warehouse in a branch the admin reaches; "" keeps the
// one it has, or takes the head office. It cannot move once stock went through
// it: its documents stay in the old branch.
func (u *Usecase) placeWarehouse(ctx context.Context, tx *gorm.DB, id string, in *entity.Warehouse) error {
	if id != "" {
		cur, err := u.lockWarehouse(ctx, tx, id)
		if err != nil {
			return err
		}
		if in.BranchID == "" {
			in.BranchID = cur.BranchID
		}
		if in.BranchID == cur.BranchID {
			return nil
		}
		if cur.HasMovement || cur.IsOnline {
			return apperror.New(apperror.WarehouseNotEmpty, "a warehouse that was used or ships online orders stays in its branch").
				WithDetails(map[string]string{"branch_id": "cannot change"})
		}
	}
	if in.BranchID != "" && !validID(in.BranchID) {
		return invalid("branch_id", "unknown branch")
	}
	// Locked, so two first warehouses cannot both become the online one.
	b, err := u.branches.Get(ctx, tx, in.BranchID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return invalid("branch_id", "unknown branch")
	}
	if err != nil {
		return internal(ctx, "failed to read branch", err)
	}
	in.BranchID, in.IsOnline = b.ID, id == "" && b.OnlineWarehouse == ""
	return nil
}

// SetWarehouseActive switches a warehouse off only when it holds nothing and
// online orders do not ship from it.
func (u *Usecase) SetWarehouseActive(ctx context.Context, id string, active bool) (*entity.Warehouse, error) {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		w, err := u.lockWarehouse(ctx, tx, id)
		if err != nil {
			return err
		}
		if !active {
			if w.IsOnline {
				return apperror.New(apperror.WarehouseNotEmpty, "online orders ship from this warehouse; pick another online warehouse first")
			}
			if w.HasStock {
				return apperror.New(apperror.WarehouseNotEmpty, "the warehouse still holds stock; move or adjust it first")
			}
		}
		if err := u.repo.SetWarehouseActive(ctx, tx, id, active); err != nil {
			return internal(ctx, "failed to update warehouse", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.warehouse(ctx, id)
}

// SetOnlineWarehouse moves a branch's online orders to another warehouse. Refused while
// unpaid orders still hold stock in the current one: their reservations
// would point at the wrong warehouse.
func (u *Usecase) SetOnlineWarehouse(ctx context.Context, id string) (*entity.Warehouse, error) {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		w, err := u.lockWarehouse(ctx, tx, id)
		if err != nil {
			return err
		}
		if w.IsOnline {
			return nil
		}
		if !w.IsActive {
			return apperror.New(apperror.WarehouseInactive, "the warehouse is switched off")
		}
		all, err := u.repo.Warehouses(ctx, true)
		if err != nil {
			return internal(ctx, "failed to list warehouses", err)
		}
		for _, cur := range all {
			if !cur.IsOnline || cur.BranchID != w.BranchID {
				continue
			}
			held, err := u.repo.WarehouseReserved(ctx, tx, cur.ID)
			if err != nil {
				return internal(ctx, "failed to check reservations", err)
			}
			if held {
				return apperror.New(apperror.WarehouseHasReservations,
					"unpaid orders still hold stock in the online warehouse; try again once they are paid or cancelled")
			}
		}
		if err := u.repo.SetOnlineWarehouse(ctx, tx, id); err != nil {
			return internal(ctx, "failed to set the online warehouse", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.warehouse(ctx, id)
}

// --- Units ------------------------------------------------------------------------

func (u *Usecase) Units(ctx context.Context) ([]entity.Unit, error) {
	out, err := u.repo.Units(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to list units", err)
	}
	return out, nil
}

func (u *Usecase) SaveUnit(ctx context.Context, id string, in entity.Unit) (*entity.Unit, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if !codePattern.MatchString(in.Code) {
		return nil, invalid("code", "1–16 letters, digits, - or _")
	}
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 50 {
		return nil, invalid("name", "1–50 characters")
	}
	if id == "" {
		in.ID, in.IsActive = utils.NewID(), true
	} else if !validID(id) {
		return nil, apperror.New(apperror.UnitNotFound, "unit not found")
	} else {
		in.ID = id
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if id != "" {
			cur, err := u.repo.Unit(ctx, tx, id)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.New(apperror.UnitNotFound, "unit not found")
			}
			if err != nil {
				return internal(ctx, "failed to read unit", err)
			}
			// Quantities already recorded in the unit must stay valid.
			if cur.InUse && cur.AllowDecimal && !in.AllowDecimal {
				return apperror.New(apperror.UnitInUse, "the unit is in use; it cannot stop allowing decimals")
			}
			if cur.IsSystem && cur.Code != in.Code {
				return apperror.New(apperror.UnitInUse, "a built-in unit keeps its code")
			}
			if cur.InUse && !in.IsActive && cur.IsActive {
				return apperror.New(apperror.UnitInUse, "the unit is in use; it cannot be switched off")
			}
		}
		taken, err := u.repo.UnitCodeTaken(ctx, tx, in.Code, id)
		if err != nil {
			return internal(ctx, "failed to check unit code", err)
		}
		if taken {
			return apperror.New(apperror.UnitCodeTaken, "another unit uses this code").
				WithDetails(map[string]string{"code": in.Code})
		}
		if id == "" {
			err = u.repo.CreateUnit(ctx, tx, &in)
		} else {
			err = u.repo.UpdateUnit(ctx, tx, &in)
		}
		if err != nil {
			return internal(ctx, "failed to save unit", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out, err := u.repo.Unit(ctx, nil, in.ID)
	if err != nil {
		return nil, internal(ctx, "failed to read unit", err)
	}
	return out, nil
}
