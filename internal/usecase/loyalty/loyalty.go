// Package loyalty gives shoppers points for completed orders and a tier for
// the points of the current year (RFC 0015).
package loyalty

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

var _ usecase.LoyaltyUsecase = (*Usecase)(nil)

const (
	settingsKey = entity.SettingLoyalty
	maxTiers    = 10
	maxNameLen  = 30
	maxPoints   = 1_000_000_000
)

// maxAmount keeps one point within reach of a real order.
var maxAmount = decimal.NewFromInt(1_000_000_000)

type Usecase struct {
	settings repository.SettingsRepository
	repo     repository.LoyaltyRepository
}

func NewUsecase(settings repository.SettingsRepository, repo repository.LoyaltyRepository) *Usecase {
	return &Usecase{settings: settings, repo: repo}
}

func (u *Usecase) Settings(ctx context.Context) (*entity.LoyaltySettings, error) {
	var s entity.LoyaltySettings
	found, err := u.settings.Get(ctx, settingsKey, &s)
	if err != nil {
		return nil, internal(ctx, "failed to read loyalty settings", err)
	}
	if !found {
		s = entity.DefaultLoyaltySettings()
	}
	return &s, nil
}

// SaveSettings applies to orders completed from now on; points already earned
// stay, while tiers follow the new limits at once.
func (u *Usecase) SaveSettings(ctx context.Context, in entity.LoyaltySettings) (*entity.LoyaltySettings, error) {
	cur, err := u.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if err := clean(&in, cur); err != nil {
		return nil, err
	}
	if err := u.settings.Put(ctx, settingsKey, in); err != nil {
		return nil, internal(ctx, "failed to save loyalty settings", err)
	}
	return &in, nil
}

func clean(s, cur *entity.LoyaltySettings) error {
	if !s.AmountPerPoint.IsPositive() || s.AmountPerPoint.GreaterThan(maxAmount) || !money.Valid(s.AmountPerPoint) {
		return invalid("amount_per_point", "whole rupiah, more than 0")
	}
	if len(s.Tiers) == 0 || len(s.Tiers) > maxTiers {
		return invalid("tiers", fmt.Sprintf("1 to %d tiers", maxTiers))
	}
	names, ids, limits := map[string]bool{}, map[string]bool{}, map[int]bool{}
	for i := range s.Tiers {
		t := &s.Tiers[i]
		key := fmt.Sprintf("tiers[%d].", i)
		t.Name = strings.TrimSpace(t.Name)
		if t.Name == "" {
			return invalid(key+"name", "required")
		}
		if utf8.RuneCountInString(t.Name) > maxNameLen {
			return invalid(key+"name", fmt.Sprintf("at most %d characters", maxNameLen))
		}
		if n := strings.ToLower(t.Name); names[n] {
			return invalid(key+"name", "duplicate")
		} else {
			names[n] = true
		}
		if t.MinPoints < 0 || t.MinPoints > maxPoints {
			return invalid(key+"min_points", "0 or more")
		}
		if limits[t.MinPoints] {
			return invalid(key+"min_points", "duplicate")
		}
		limits[t.MinPoints] = true
		// Only the server hands out ids: a voucher may point at one.
		if t.ID == "" {
			t.ID = utils.NewID()
		} else if _, ok := cur.RangeOf(t.ID); !ok || ids[t.ID] {
			return invalid(key+"id", "unknown tier")
		}
		ids[t.ID] = true
	}
	slices.SortFunc(s.Tiers, func(a, b entity.LoyaltyTier) int { return a.MinPoints - b.MinPoints })
	if s.Tiers[0].MinPoints != 0 {
		return invalid("tiers", "one tier must start at 0")
	}
	return nil
}

func (u *Usecase) Award(ctx context.Context, tx *gorm.DB, s *entity.LoyaltySettings, orders []*entity.Order) error {
	year := currentYear()
	var entries []entity.PointEntry
	for _, o := range orders {
		if o.CustomerID == nil {
			continue
		}
		if n := s.PointsFor(o); n > 0 {
			entries = append(entries, entity.PointEntry{CustomerID: *o.CustomerID, OrderID: o.ID, Year: year, Points: n})
		}
	}
	// One order for everyone, so two batches cannot deadlock on the totals.
	slices.SortFunc(entries, func(a, b entity.PointEntry) int { return strings.Compare(a.CustomerID, b.CustomerID) })
	for _, e := range entries {
		if err := u.repo.AddPoints(ctx, tx, e); err != nil {
			return err
		}
	}
	return nil
}

func (u *Usecase) SyncSale(ctx context.Context, tx *gorm.DB, saleID, customerID string, worth decimal.Decimal) error {
	s, err := u.Settings(ctx)
	if err != nil {
		return err
	}
	had, err := u.repo.SalePoints(ctx, tx, saleID)
	if err != nil {
		return internal(ctx, "failed to read points of a store sale", err)
	}
	e, ok := s.SaleEntry(had, worth, currentYear())
	if !ok {
		return nil
	}
	e.CustomerID, e.StoreSaleID = customerID, saleID
	if err := u.repo.AddSalePoints(ctx, tx, e); err != nil {
		return internal(ctx, "failed to save points of a store sale", err)
	}
	return nil
}

func (u *Usecase) Status(ctx context.Context, customerID string) (*entity.LoyaltyStatus, error) {
	s, err := u.Settings(ctx)
	if err != nil {
		return nil, err
	}
	out := &entity.LoyaltyStatus{Settings: *s, Year: currentYear()}
	if out.Points, err = u.repo.Points(ctx, customerID, out.Year); err != nil {
		return nil, internal(ctx, "failed to load points", err)
	}
	out.Tier, out.Next = s.TierFor(out.Points)
	return out, nil
}

// currentYear is the year in WIB; points reset when it changes.
func currentYear() int { return clock.Today().Year() }

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
