// Package inventory serves the admin's stock module.
package inventory

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.InventoryUsecase = (*Usecase)(nil)

const (
	defaultLimit = 20
	maxLimit     = 100
	maxSearch    = 100
)

type Usecase struct {
	repo repository.InventoryRepository
}

func NewUsecase(repo repository.InventoryRepository) *Usecase {
	return &Usecase{repo: repo}
}

func (u *Usecase) Stock(ctx context.Context, f entity.StockFilter) (*entity.StockList, error) {
	if !f.Level.Valid() {
		return nil, invalid("level", "must be low or out")
	}
	switch f.Sort {
	case "":
		f.Sort = entity.StockSortName
	case entity.StockSortName, entity.StockSortAvailable:
	default:
		return nil, invalid("sort", "must be name or available")
	}
	f.Search = search(f.Search)
	f.Page, f.Limit = paging(f.Page, f.Limit)
	out, err := u.repo.Stock(ctx, f, entity.LowStockThreshold)
	if err != nil {
		logger.ErrorCtx(ctx, "failed to list stock", "error", err)
		return nil, apperror.New(apperror.InternalError, "failed to list stock")
	}
	return out, nil
}

func (u *Usecase) Movements(ctx context.Context, f entity.StockMovementFilter) (*entity.StockLedger, error) {
	if f.Reason != "" && !slices.Contains(entity.StockReasons, f.Reason) {
		return nil, invalid("reason", "unknown reason")
	}
	f.Search = search(f.Search)
	f.Page, f.Limit = paging(f.Page, f.Limit)
	out, err := u.repo.Movements(ctx, f)
	if err != nil {
		logger.ErrorCtx(ctx, "failed to list stock movements", "error", err)
		return nil, apperror.New(apperror.InternalError, "failed to list stock movements")
	}
	return out, nil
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

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
