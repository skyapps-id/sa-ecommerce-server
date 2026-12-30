// Package flashsale manages flash sale sessions (RFC 0009). Prices apply in
// the catalog, cart and checkout through the live offer read with a variant;
// the order flow claims the quota.
package flashsale

import (
	"context"
	"errors"
	"fmt"
	"strconv"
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

const (
	listLimit     = 100
	searchLimit   = 20
	maxTitleLen   = 100
	maxQuota      = 100000
	maxLimitPer   = entity.CartMaxQuantity
	maxSearchTerm = 100
)

var _ usecase.FlashSaleUsecase = (*Usecase)(nil)

type Usecase struct {
	sales repository.FlashSaleRepository
	tm    usecase.TransactionManager
}

func NewUsecase(sales repository.FlashSaleRepository, tm usecase.TransactionManager) *Usecase {
	return &Usecase{sales: sales, tm: tm}
}

func (u *Usecase) List(ctx context.Context) ([]entity.FlashSale, error) {
	out, err := u.sales.FindAll(ctx, listLimit)
	if err != nil {
		return nil, internal(ctx, "failed to list flash sales", err)
	}
	return out, nil
}

func (u *Usecase) Get(ctx context.Context, id string) (*entity.FlashSale, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	s, err := u.sales.FindByID(ctx, nil, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read flash sale", err)
	}
	return s, nil
}

func (u *Usecase) Current(ctx context.Context) (*entity.FlashSale, error) {
	now := clock.Now()
	s, err := u.sales.FindCurrent(ctx, now, now.Add(entity.FlashSaleUpcomingWindow))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, internal(ctx, "failed to read flash sale", err)
	}
	items := s.Items[:0]
	for _, it := range s.Items {
		if it.Buyable() {
			items = append(items, it)
		}
	}
	s.Items = items
	return s, nil
}

func (u *Usecase) SearchVariants(ctx context.Context, query string) ([]entity.FlashVariant, error) {
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > maxSearchTerm {
		return nil, invalid("q", "at most 100 characters")
	}
	out, err := u.sales.SearchVariants(ctx, query, searchLimit)
	if err != nil {
		return nil, internal(ctx, "failed to search variants", err)
	}
	return out, nil
}

func (u *Usecase) Create(ctx context.Context, in usecase.FlashSaleInput) (*entity.FlashSale, error) {
	s, err := normalize(in)
	if err != nil {
		return nil, err
	}
	if !s.EndsAt.After(clock.Now()) {
		return nil, invalid("ends_at", "must be in the future")
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.sales.LockSchedule(ctx, tx); err != nil {
			return err
		}
		if err := u.checkItems(ctx, tx, s, nil); err != nil {
			return err
		}
		if err := u.checkOverlap(ctx, tx, s); err != nil {
			return err
		}
		return u.sales.Create(ctx, tx, s)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save flash sale", err)
	}
	return u.Get(ctx, s.ID)
}

func (u *Usecase) Update(ctx context.Context, id string, in usecase.FlashSaleInput) (*entity.FlashSale, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	s, err := normalize(in)
	if err != nil {
		return nil, err
	}
	s.ID = id
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.sales.LockSchedule(ctx, tx); err != nil {
			return err
		}
		cur, err := u.sales.FindByID(ctx, tx, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound()
		}
		if err != nil {
			return err
		}
		if err := checkLocks(cur, s); err != nil {
			return err
		}
		if err := u.checkItems(ctx, tx, s, cur); err != nil {
			return err
		}
		if err := u.checkOverlap(ctx, tx, s); err != nil {
			return err
		}
		return u.sales.Update(ctx, tx, s)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save flash sale", err)
	}
	return u.Get(ctx, id)
}

func (u *Usecase) Delete(ctx context.Context, id string) error {
	if !validID(id) {
		return errNotFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.sales.FindByID(ctx, tx, id); errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound()
		} else if err != nil {
			return err
		}
		used, err := u.sales.HasOrders(ctx, tx, id)
		if err != nil {
			return err
		}
		if used {
			return apperror.New(apperror.FlashSaleInUse, "this flash sale has orders; switch it off instead")
		}
		return u.sales.Delete(ctx, tx, id)
	})
	return wrap(ctx, "failed to delete flash sale", err)
}

// checkLocks applies what a started session fixes (RFC 0009 §1): its start,
// the price of every item, quotas below what was sold, and items with sales.
// An ended session cannot change at all.
func checkLocks(cur, next *entity.FlashSale) error {
	now := clock.Now()
	if !cur.EndsAt.After(now) {
		return locked("", "this flash sale has ended")
	}
	started := cur.Started(now)
	if started {
		if !next.StartsAt.Equal(cur.StartsAt) {
			return locked("starts_at", "the start of a running flash sale cannot change")
		}
		if !next.EndsAt.After(now) {
			return invalid("ends_at", "must be in the future; switch the flash sale off to stop it now")
		}
	}
	listed := make(map[string]bool, len(next.Items))
	for i, it := range next.Items {
		listed[it.VariantID] = true
		for _, old := range cur.Items {
			if old.VariantID != it.VariantID {
				continue
			}
			field := fmt.Sprintf("items[%d].", i)
			if started && !old.FlashPrice.Equal(it.FlashPrice) {
				return locked(field+"flash_price", "the flash price cannot change once the sale has started")
			}
			if it.Quota < old.Sold {
				return locked(field+"quota", "at least "+strconv.Itoa(old.Sold)+", the number already sold")
			}
		}
	}
	for _, old := range cur.Items {
		if !listed[old.VariantID] && old.Sold > 0 {
			return locked("items", "an item that has sold cannot be removed").
				WithDetails(map[string]string{"items": "an item that has sold cannot be removed", "variant_id": old.VariantID})
		}
	}
	return nil
}

// checkItems checks every variant exists and is cheaper at the flash price,
// and carries over the IDs of items cur already has. A started item keeps its
// price, so it is not compared again with a normal price changed since.
func (u *Usecase) checkItems(ctx context.Context, tx *gorm.DB, s, cur *entity.FlashSale) error {
	ids := make([]string, len(s.Items))
	for i, it := range s.Items {
		ids[i] = it.VariantID
	}
	found, err := u.sales.Variants(ctx, tx, ids)
	if err != nil {
		return err
	}
	byID := make(map[string]entity.FlashVariant, len(found))
	for _, v := range found {
		byID[v.Variant.ID] = v
	}
	old := map[string]entity.FlashSaleItem{}
	if cur != nil {
		for _, it := range cur.Items {
			old[it.VariantID] = it
		}
	}
	for i := range s.Items {
		it := &s.Items[i]
		field := fmt.Sprintf("items[%d].", i)
		v, ok := byID[it.VariantID]
		if !ok {
			return apperror.New(apperror.VariantNotFound, "variant not found").
				WithDetails(map[string]string{field + "variant_id": "not found"})
		}
		prev, had := old[it.VariantID]
		if had {
			it.ID = prev.ID
		}
		if had && prev.FlashPrice.Equal(it.FlashPrice) {
			continue
		}
		if !it.FlashPrice.LessThan(v.Variant.Price) {
			return invalid(field+"flash_price", "must be below the normal price "+v.Variant.Price.StringFixed(0))
		}
	}
	return nil
}

func (u *Usecase) checkOverlap(ctx context.Context, tx *gorm.DB, s *entity.FlashSale) error {
	if !s.IsActive {
		return nil
	}
	others, err := u.sales.Overlapping(ctx, tx, s)
	if err != nil {
		return err
	}
	if len(others) > 0 {
		o := others[0]
		return apperror.New(apperror.FlashSaleOverlap, "another flash sale runs at the same time").
			WithDetails(map[string]string{"id": o.ID, "title": o.Title})
	}
	return nil
}

// normalize trims and checks the input and builds the session from it.
func normalize(in usecase.FlashSaleInput) (*entity.FlashSale, error) {
	s := &entity.FlashSale{
		Title: strings.TrimSpace(in.Title), StartsAt: in.StartsAt.UTC(), EndsAt: in.EndsAt.UTC(),
		IsActive: in.IsActive,
	}
	if n := utf8.RuneCountInString(s.Title); n == 0 || n > maxTitleLen {
		return nil, invalid("title", "required, at most 100 characters")
	}
	if s.StartsAt.IsZero() || s.EndsAt.IsZero() {
		return nil, invalid("starts_at", "start and end are required")
	}
	if !s.StartsAt.Before(s.EndsAt) {
		return nil, invalid("ends_at", "must be after starts_at")
	}
	if len(in.Items) == 0 || len(in.Items) > entity.MaxFlashSaleItems {
		return nil, invalid("items", "1 to 100 items")
	}
	seen := make(map[string]bool, len(in.Items))
	s.Items = make([]entity.FlashSaleItem, len(in.Items))
	for i, it := range in.Items {
		field := fmt.Sprintf("items[%d].", i)
		id := strings.ToLower(strings.TrimSpace(it.VariantID))
		if !validID(id) {
			return nil, invalid(field+"variant_id", "must be a variant id")
		}
		if seen[id] {
			return nil, invalid(field+"variant_id", "listed twice")
		}
		seen[id] = true
		if !it.FlashPrice.IsPositive() || !it.FlashPrice.Equal(it.FlashPrice.Truncate(0)) {
			return nil, invalid(field+"flash_price", "a whole rupiah amount above 0")
		}
		if it.Quota < 1 || it.Quota > maxQuota {
			return nil, invalid(field+"quota", "1 to 100000")
		}
		if l := it.PerCustomerLimit; l != nil && (*l < 1 || *l > maxLimitPer) {
			return nil, invalid(field+"per_customer_limit", "empty, or 1 to 99")
		}
		s.Items[i] = entity.FlashSaleItem{
			VariantID: id, FlashPrice: it.FlashPrice, Quota: it.Quota,
			PerCustomerLimit: it.PerCustomerLimit, SortOrder: i,
		}
	}
	return s, nil
}

func errNotFound() error {
	return apperror.New(apperror.FlashSaleNotFound, "flash sale not found")
}

func locked(field, msg string) *apperror.AppError {
	e := apperror.New(apperror.FlashSaleLocked, msg)
	if field != "" {
		e = e.WithDetails(map[string]string{field: msg})
	}
	return e
}

func wrap(ctx context.Context, msg string, err error) error {
	if apperror.Unexpected(err) {
		return internal(ctx, msg, err)
	}
	return err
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
