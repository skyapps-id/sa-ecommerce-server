// Package customer is the admin's view of customers, online and in the stores
// (RFC 0015).
package customer

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.CustomerUsecase = (*Usecase)(nil)

type Usecase struct {
	customers repository.CustomerDirectory
	addresses repository.AddressRepository
	loyalty   usecase.LoyaltyUsecase
	tm        usecase.TransactionManager
}

func NewUsecase(customers repository.CustomerDirectory, addresses repository.AddressRepository,
	loyalty usecase.LoyaltyUsecase, tm usecase.TransactionManager) *Usecase {
	return &Usecase{customers: customers, addresses: addresses, loyalty: loyalty, tm: tm}
}

func tidy(query *string, page, limit *int) {
	*page = max(*page, 1)
	if *limit < 1 || *limit > 100 {
		*limit = 20
	}
	*query = strings.TrimSpace(*query)
	if utf8.RuneCountInString(*query) > 100 {
		*query = string([]rune(*query)[:100])
	}
}

func notFound() error { return apperror.New(apperror.CustomerNotFound, "customer not found") }

func (u *Usecase) List(ctx context.Context, f entity.CustomerFilter) ([]entity.CustomerRow, bool, error) {
	s, err := u.loyalty.Settings(ctx)
	if err != nil {
		return nil, false, err
	}
	var ranges []entity.PointRange
	for _, id := range f.Tiers {
		r, ok := s.RangeOf(id)
		if !ok {
			return nil, false, apperror.New(apperror.ValidationFailed, "invalid tier").
				WithDetails(map[string]string{"tier": "unknown tier"})
		}
		ranges = append(ranges, r)
	}
	tidy(&f.Query, &f.Page, &f.Limit)
	rows, more, err := u.customers.ListAdmin(ctx, f, clock.Today().Year(), ranges)
	if err != nil {
		return nil, false, internal(ctx, "failed to list customers", err)
	}
	if s.Enabled {
		for i := range rows {
			rows[i].Tier, _ = s.TierFor(rows[i].Points)
		}
	}
	return rows, more, nil
}

func (u *Usecase) Get(ctx context.Context, id string) (*entity.CustomerDetail, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, notFound()
	}
	c, err := u.customers.FindByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to load customer", err)
	}
	addresses, err := u.addresses.List(ctx, id)
	if err != nil {
		return nil, internal(ctx, "failed to load addresses", err)
	}
	stats, err := u.customers.Stats(ctx, id)
	if err != nil {
		return nil, internal(ctx, "failed to load customer stats", err)
	}
	loyalty, err := u.loyalty.Status(ctx, id)
	if err != nil {
		return nil, err
	}
	return &entity.CustomerDetail{Customer: *c, Addresses: addresses, Stats: *stats, Loyalty: *loyalty}, nil
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}
