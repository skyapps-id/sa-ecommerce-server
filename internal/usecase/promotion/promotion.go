// Package promotion manages promotions and vouchers and prices carts with
// them (RFC 0018). The rules themselves are entity.PromotionCart.
package promotion

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.PromotionUsecase = (*Usecase)(nil)

const (
	maxNameLen        = 100
	maxDescriptionLen = 500
	maxTargets        = 500
	maxPriority       = 1000
	maxLimit          = 10_000_000
	maxPieces         = entity.CartMaxQuantity
)

type Usecase struct {
	repo    repository.PromotionRepository
	loyalty usecase.LoyaltyUsecase
	tm      usecase.TransactionManager
}

func NewUsecase(repo repository.PromotionRepository, loyalty usecase.LoyaltyUsecase, tm usecase.TransactionManager) *Usecase {
	return &Usecase{repo: repo, loyalty: loyalty, tm: tm}
}

func (u *Usecase) List(ctx context.Context, f entity.PromotionFilter) ([]entity.Promotion, bool, error) {
	for _, s := range f.States {
		if !slices.Contains(entity.PromotionStates, s) {
			return nil, false, invalid("state", "one of live, scheduled, draft, paused, ended")
		}
	}
	for _, k := range f.Kinds {
		if k != entity.PromotionAuto && k != entity.PromotionVoucher {
			return nil, false, invalid("kind", "one of auto, voucher")
		}
	}
	if f.Query = strings.TrimSpace(f.Query); utf8.RuneCountInString(f.Query) > maxNameLen {
		return nil, false, invalid("q", "at most 100 characters")
	}
	out, more, err := u.repo.List(ctx, f, clock.Now())
	if err != nil {
		return nil, false, internal(ctx, "failed to list promotions", err)
	}
	return out, more, nil
}

func (u *Usecase) Get(ctx context.Context, id string) (*entity.Promotion, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	p, err := u.repo.Find(ctx, nil, id)
	if err != nil {
		return nil, wrap(ctx, "failed to read promotion", notFound(err, errNotFound))
	}
	if p.Names, err = u.repo.Names(ctx, p); err != nil {
		return nil, internal(ctx, "failed to read promotion targets", err)
	}
	return p, nil
}

func (u *Usecase) Create(ctx context.Context, in usecase.PromotionInput) (*entity.Promotion, error) {
	p, err := u.clean(ctx, in.Promotion)
	if err != nil {
		return nil, err
	}
	code := ""
	if p.Kind == entity.PromotionVoucher && strings.TrimSpace(in.Code) != "" {
		if code, err = cleanCode("code", in.Code); err != nil {
			return nil, err
		}
	}
	p.Status = entity.PromotionDraft
	if in.Activate {
		if p.Kind == entity.PromotionVoucher && code == "" {
			return nil, invalid("code", "a voucher needs a code before it can start")
		}
		if err := notOver(&p); err != nil {
			return nil, err
		}
		p.Status = entity.PromotionActive
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.repo.Create(ctx, tx, &p); err != nil {
			return err
		}
		if code == "" {
			return nil
		}
		n, err := u.repo.AddVouchers(ctx, tx, p.ID, []string{code}, nil)
		if err == nil && n == 0 {
			err = errCodeTaken(code)
		}
		return err
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save promotion", err)
	}
	return u.Get(ctx, p.ID)
}

func (u *Usecase) Update(ctx context.Context, id string, in usecase.PromotionInput) (*entity.Promotion, error) {
	p, err := u.clean(ctx, in.Promotion)
	if err != nil {
		return nil, err
	}
	err = u.change(ctx, id, func(tx *gorm.DB, cur *entity.Promotion) error {
		if cur.Status == entity.PromotionEnded {
			return errStatus("an ended promotion cannot change")
		}
		// Shoppers are using it right now: its rules must not move under them.
		if cur.State(clock.Now()) == entity.PromotionStateLive {
			return errStatus("a live promotion cannot change; pause it first")
		}
		if p.Kind != cur.Kind {
			used, err := u.repo.HasOrders(ctx, tx, id)
			if err != nil {
				return err
			}
			if used {
				return apperror.New(apperror.PromotionInUse, "orders used this promotion; its kind cannot change")
			}
			codes, err := u.repo.HasVouchers(ctx, tx, id)
			if err != nil {
				return err
			}
			switch {
			case codes && p.Kind == entity.PromotionAuto:
				return invalid("kind", "delete its codes first")
			case !codes && p.Kind == entity.PromotionVoucher && cur.Status != entity.PromotionDraft:
				return invalid("kind", "a voucher needs a code; make a new promotion instead")
			}
		}
		p.ID = id
		return u.repo.Update(ctx, tx, &p)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save promotion", err)
	}
	return u.Get(ctx, id)
}

func (u *Usecase) SetStatus(ctx context.Context, id string, a usecase.PromotionAction) (*entity.Promotion, error) {
	err := u.change(ctx, id, func(tx *gorm.DB, cur *entity.Promotion) error {
		var to entity.PromotionStatus
		switch {
		case cur.Status == entity.PromotionEnded:
			return errStatus("this promotion has ended")
		case a == usecase.PromotionActivate:
			to = entity.PromotionActive
			if err := notOver(cur); err != nil {
				return err
			}
			if cur.Kind == entity.PromotionVoucher {
				ok, err := u.repo.HasVouchers(ctx, tx, id)
				if err != nil {
					return err
				}
				if !ok {
					return invalid("code", "a voucher needs a code before it can start")
				}
			}
		case a == usecase.PromotionPause && cur.Status == entity.PromotionActive:
			to = entity.PromotionPaused
		case a == usecase.PromotionEnd && cur.Status != entity.PromotionDraft:
			to = entity.PromotionEnded
		default:
			return errStatus("this promotion cannot do that now")
		}
		return u.repo.SetStatus(ctx, tx, id, to)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to change promotion status", err)
	}
	return u.Get(ctx, id)
}

func (u *Usecase) Delete(ctx context.Context, id string) error {
	err := u.change(ctx, id, func(tx *gorm.DB, _ *entity.Promotion) error {
		used, err := u.repo.HasOrders(ctx, tx, id)
		if err != nil {
			return err
		}
		if used {
			return errInUse()
		}
		return u.repo.Delete(ctx, tx, id)
	})
	if isForeignKey(err) {
		// An order took it in the meantime.
		err = errInUse()
	}
	return wrap(ctx, "failed to delete promotion", err)
}

// change runs fn on the locked promotion.
func (u *Usecase) change(ctx context.Context, id string, fn func(tx *gorm.DB, cur *entity.Promotion) error) error {
	if !validID(id) {
		return errNotFound()
	}
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		cur, err := u.repo.Lock(ctx, tx, id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		return fn(tx, cur)
	})
}

func (u *Usecase) Orders(ctx context.Context, id string, page, limit int) ([]entity.PromotionUse, bool, error) {
	if !validID(id) {
		return nil, false, errNotFound()
	}
	out, more, err := u.repo.Orders(ctx, id, page, limit)
	if err != nil {
		return nil, false, internal(ctx, "failed to list promotion orders", err)
	}
	return out, more, nil
}

// clean checks a promotion and clears the fields its choices do not use.
func (u *Usecase) clean(ctx context.Context, p entity.Promotion) (entity.Promotion, error) {
	fail := func(field, reason string) (entity.Promotion, error) { return p, invalid(field, reason) }

	p.Name, p.Description = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description)
	if n := utf8.RuneCountInString(p.Name); n == 0 || n > maxNameLen {
		return fail("name", "required, at most 100 characters")
	}
	if utf8.RuneCountInString(p.Description) > maxDescriptionLen {
		return fail("description", "at most 500 characters")
	}
	texts := map[string]entity.PromotionTranslation{}
	for loc, t := range p.Translations {
		field := "translations." + loc
		if !locale.IsTranslated(loc) {
			return fail(field, "unknown language")
		}
		t.Name, t.Description = strings.TrimSpace(t.Name), strings.TrimSpace(t.Description)
		if utf8.RuneCountInString(t.Name) > maxNameLen || utf8.RuneCountInString(t.Description) > maxDescriptionLen {
			return fail(field, "too long")
		}
		if t.Name != "" || t.Description != "" {
			texts[loc] = t
		}
	}
	p.Translations = texts

	if p.Kind != entity.PromotionAuto && p.Kind != entity.PromotionVoucher {
		return fail("kind", "auto or voucher")
	}
	if p.Kind == entity.PromotionAuto {
		p.IsListed = true
	}
	if p.StartsAt.IsZero() {
		p.StartsAt = clock.Now()
	}
	if p.EndsAt != nil && !p.EndsAt.After(p.StartsAt) {
		return fail("ends_at", "must be after the start")
	}
	if p.Priority < 0 || p.Priority > maxPriority {
		return fail("priority", "0 to 1000")
	}

	if err := u.cleanAudience(ctx, &p); err != nil {
		return p, err
	}
	switch p.Scope {
	case entity.PromotionScopeAll:
		p.CategoryIDs, p.ProductIDs = nil, nil
	case entity.PromotionScopeCategories:
		p.ProductIDs = nil
		if len(p.CategoryIDs) == 0 {
			return fail("category_ids", "choose at least one")
		}
	case entity.PromotionScopeProducts:
		p.CategoryIDs, p.ExcludedIDs = nil, nil
		if len(p.ProductIDs) == 0 {
			return fail("product_ids", "choose at least one")
		}
	default:
		return fail("scope", "all, categories or products")
	}
	for field, ids := range map[string]*[]string{"category_ids": &p.CategoryIDs, "product_ids": &p.ProductIDs,
		"excluded_ids": &p.ExcludedIDs, "customer_ids": &p.CustomerIDs} {
		if *ids = unique(*ids); len(*ids) > maxTargets {
			return fail(field, fmt.Sprintf("at most %d", maxTargets))
		}
		for _, id := range *ids {
			if !validID(id) {
				return fail(field, "unknown")
			}
		}
	}

	if p.MinSpend.IsNegative() || !money.Valid(p.MinSpend) {
		return fail("min_spend", "whole rupiah, 0 or more")
	}
	if p.MinQuantity < 0 || p.MinQuantity > maxPieces*entity.CartMaxLines {
		return fail("min_quantity", "0 or more")
	}
	if err := cleanReward(&p); err != nil {
		return p, err
	}
	if !validLimit(p.UsageLimit) {
		return fail("usage_limit", "1 or more")
	}
	if !validLimit(p.PerCustomerLimit) {
		return fail("per_customer_limit", "1 or more")
	}
	return p, nil
}

func (u *Usecase) cleanAudience(ctx context.Context, p *entity.Promotion) error {
	tiers, customers := p.TierIDs, p.CustomerIDs
	p.TierIDs, p.CustomerIDs = nil, nil
	switch p.Audience {
	case entity.AudienceEveryone, entity.AudienceMembers, entity.AudienceNewCustomers:
	case entity.AudienceTiers:
		if len(tiers) == 0 {
			return invalid("tier_ids", "choose at least one")
		}
		s, err := u.loyalty.Settings(ctx)
		if err != nil {
			return err
		}
		p.TierIDs = unique(tiers)
		for _, id := range p.TierIDs {
			if _, ok := s.RangeOf(id); !ok {
				return invalid("tier_ids", "unknown tier")
			}
		}
	case entity.AudienceCustomers:
		if len(customers) == 0 {
			return invalid("customer_ids", "choose at least one")
		}
		p.CustomerIDs = customers
	default:
		return invalid("audience", "everyone, members, new_customers, tiers or customers")
	}
	return nil
}

func cleanReward(p *entity.Promotion) error {
	percent, amount, most, buy, get := p.Percent, p.Amount, p.MaxDiscount, p.BuyQuantity, p.GetQuantity
	p.Percent, p.Amount, p.MaxDiscount, p.BuyQuantity, p.GetQuantity = decimal.Zero, decimal.Zero, nil, 0, 0
	if most != nil && (!most.IsPositive() || !money.Valid(*most)) {
		return invalid("max_discount", "whole rupiah, more than 0")
	}
	switch p.Reward {
	case entity.RewardPercentage:
		if !percent.IsPositive() || percent.GreaterThan(decimal.NewFromInt(100)) || !percent.Equal(percent.Truncate(2)) {
			return invalid("percent", "more than 0, at most 100")
		}
		p.Percent, p.MaxDiscount = percent, most
	case entity.RewardFixedAmount:
		if !amount.IsPositive() || !money.Valid(amount) {
			return invalid("amount", "whole rupiah, more than 0")
		}
		p.Amount = amount
	case entity.RewardBuyXGetY:
		if buy < 1 || buy > maxPieces {
			return invalid("buy_quantity", "1 to 99")
		}
		if get < 1 || get > maxPieces {
			return invalid("get_quantity", "1 to 99")
		}
		p.BuyQuantity, p.GetQuantity = buy, get
	case entity.RewardFreeShipping:
		p.MaxDiscount = most
	default:
		return invalid("reward", "percentage, fixed_amount, buy_x_get_y or free_shipping")
	}
	return nil
}

func notOver(p *entity.Promotion) error {
	if p.EndsAt != nil && !p.EndsAt.After(clock.Now()) {
		return invalid("ends_at", "must be in the future")
	}
	return nil
}

func validLimit(n *int) bool { return n == nil || *n > 0 && *n <= maxLimit }

func validID(id string) bool { return uuid.Validate(id) == nil }

func unique(ids []string) []string {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

func errNotFound() error { return apperror.New(apperror.PromotionNotFound, "promotion not found") }

func errInUse() error {
	return apperror.New(apperror.PromotionInUse, "orders used this promotion; end it instead")
}

func errStatus(msg string) error { return apperror.New(apperror.PromotionInvalidStatus, msg) }

func errVoucherNotFound() error { return apperror.New(apperror.VoucherNotFound, "voucher not found") }

func errCodeTaken(code string) error {
	return apperror.New(apperror.VoucherCodeTaken, "this code exists already").WithDetails(map[string]string{"code": code})
}

// notFound turns a missing row into the business error made by e.
func notFound(err error, e func() error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return e()
	}
	return err
}

func isForeignKey(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

// wrap passes business errors through and hides the rest.
func wrap(ctx context.Context, msg string, err error) error {
	if err == nil {
		return nil
	}
	var appErr *apperror.AppError
	if errors.As(err, &appErr) {
		return err
	}
	return internal(ctx, msg, err)
}
