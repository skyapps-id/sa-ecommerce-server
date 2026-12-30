// Package review lets shoppers review what they bought and the store decide
// what is shown (RFC 0016).
package review

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

var _ usecase.ReviewUsecase = (*Usecase)(nil)

const (
	settingsKey   = "reviews"
	maxCommentLen = 1000
	maxReplyLen   = 1000
)

// Orders opens an order for whoever may see it.
type Orders interface {
	Get(ctx context.Context, orderNo string, access usecase.OrderAccess) (*entity.Order, error)
}

type Usecase struct {
	settings repository.SettingsRepository
	repo     repository.ReviewRepository
	orders   Orders
}

func NewUsecase(settings repository.SettingsRepository, repo repository.ReviewRepository, orders Orders) *Usecase {
	return &Usecase{settings: settings, repo: repo, orders: orders}
}

func (u *Usecase) Settings(ctx context.Context) (*entity.ReviewSettings, error) {
	s := entity.DefaultReviewSettings()
	if _, err := u.settings.Get(ctx, settingsKey, &s); err != nil {
		return nil, internal(ctx, "failed to read review settings", err)
	}
	return &s, nil
}

func (u *Usecase) SaveSettings(ctx context.Context, in entity.ReviewSettings) (*entity.ReviewSettings, error) {
	if err := u.settings.Put(ctx, settingsKey, in); err != nil {
		return nil, internal(ctx, "failed to save review settings", err)
	}
	return &in, nil
}

func (u *Usecase) ListPublic(ctx context.Context, f entity.ReviewFilter) ([]entity.ProductReview, bool, error) {
	if uuid.Validate(f.ProductID) != nil {
		return nil, false, apperror.New(apperror.ProductNotFound, "product not found")
	}
	s, err := u.Settings(ctx)
	if err != nil {
		return nil, false, err
	}
	if !s.Enabled {
		return nil, false, nil
	}
	f.Statuses = []entity.ReviewStatus{entity.ReviewVisible}
	f.Query = ""
	return u.List(ctx, f)
}

func (u *Usecase) OfOrders(ctx context.Context, orders ...entity.Order) (map[string]entity.ProductReview, bool, error) {
	s, err := u.Settings(ctx)
	if err != nil || !s.Enabled {
		return nil, false, err
	}
	var ids []string
	for i := range orders {
		if orders[i].Status == entity.OrderCompleted {
			ids = append(ids, orders[i].ID)
		}
	}
	out, err := u.repo.ByOrders(ctx, ids)
	if err != nil {
		return nil, false, internal(ctx, "failed to read reviews", err)
	}
	return out, true, nil
}

func (u *Usecase) Write(ctx context.Context, orderNo string, access usecase.OrderAccess, in usecase.ReviewInput) (*entity.ProductReview, error) {
	o, err := u.orders.Get(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(o.Items, func(it entity.OrderItem) bool { return it.VariantID == in.VariantID })
	if i < 0 {
		return nil, apperror.New(apperror.OrderNotFound, "order not found")
	}
	s, err := u.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if !s.Enabled || o.Status != entity.OrderCompleted {
		return nil, apperror.New(apperror.ReviewNotAllowed, "only items of a completed order can be reviewed, while reviews are on")
	}
	if in.Rating < 1 || in.Rating > 5 {
		return nil, invalid("rating", "1 to 5")
	}
	comment, err := cleanText("comment", in.Comment, maxCommentLen)
	if err != nil {
		return nil, err
	}
	it := o.Items[i]
	if err := u.repo.Save(ctx, &entity.ProductReview{OrderItemID: it.ID, ProductID: it.ProductID,
		Rating: in.Rating, Comment: comment}); err != nil {
		return nil, internal(ctx, "failed to save review", err)
	}
	saved, err := u.repo.ByOrders(ctx, []string{o.ID})
	if err != nil {
		return nil, internal(ctx, "failed to read review", err)
	}
	r := saved[it.ID]
	return &r, nil
}

func (u *Usecase) List(ctx context.Context, f entity.ReviewFilter) ([]entity.ProductReview, bool, error) {
	for _, r := range f.Ratings {
		if r < 1 || r > 5 {
			return nil, false, invalid("rating", "1 to 5")
		}
	}
	for _, s := range f.Statuses {
		if s != entity.ReviewVisible && s != entity.ReviewHidden {
			return nil, false, invalid("status", "visible or hidden")
		}
	}
	switch f.Sort {
	case "", entity.ReviewNewest, entity.ReviewHighest, entity.ReviewLowest:
	default:
		return nil, false, invalid("sort", "newest, highest or lowest")
	}
	f.Query = strings.TrimSpace(f.Query)
	rows, more, err := u.repo.List(ctx, f)
	if err != nil {
		return nil, false, internal(ctx, "failed to list reviews", err)
	}
	return rows, more, nil
}

func (u *Usecase) SetHidden(ctx context.Context, id string, hidden bool) (*entity.ProductReview, error) {
	return u.change(ctx, id, func() error { return u.repo.SetHidden(ctx, id, hidden) })
}

func (u *Usecase) Reply(ctx context.Context, id, reply string) (*entity.ProductReview, error) {
	reply, err := cleanText("reply", reply, maxReplyLen)
	if err != nil {
		return nil, err
	}
	return u.change(ctx, id, func() error { return u.repo.SetReply(ctx, id, reply, clock.Now()) })
}

// change applies fn and reads the review back.
func (u *Usecase) change(ctx context.Context, id string, fn func() error) (*entity.ProductReview, error) {
	if uuid.Validate(id) != nil {
		return nil, errNotFound()
	}
	if err := fn(); err != nil {
		return nil, internal(ctx, "failed to update review", err)
	}
	r, err := u.repo.FindByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read review", err)
	}
	return r, nil
}

func cleanText(field, s string, max int) (string, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if utf8.RuneCountInString(s) > max {
		return "", invalid(field, fmt.Sprintf("at most %d characters", max))
	}
	return s, nil
}

func errNotFound() error { return apperror.New(apperror.ReviewNotFound, "review not found") }

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
