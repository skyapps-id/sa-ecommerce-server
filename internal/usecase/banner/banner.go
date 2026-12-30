// Package banner manages the home page carousel (RFC 0008).
package banner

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
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

const (
	// MaxBanners bounds the list an admin manages, scheduled ones included.
	MaxBanners = 30
	// MaxLive bounds the slides the storefront shows at once.
	MaxLive     = 10
	maxTitleLen = 100
	maxURLLen   = 1000
)

var _ usecase.BannerUsecase = (*Usecase)(nil)

type Usecase struct {
	banners repository.BannerRepository
	tm      usecase.TransactionManager
}

func NewUsecase(banners repository.BannerRepository, tm usecase.TransactionManager) *Usecase {
	return &Usecase{banners: banners, tm: tm}
}

func (u *Usecase) List(ctx context.Context) ([]entity.Banner, error) {
	out, err := u.banners.FindAll(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to list banners", err)
	}
	return out, nil
}

func (u *Usecase) ListLive(ctx context.Context) ([]entity.Banner, error) {
	out, err := u.banners.FindLive(ctx, clock.Now(), MaxLive)
	if err != nil {
		return nil, internal(ctx, "failed to list banners", err)
	}
	return out, nil
}

func (u *Usecase) Get(ctx context.Context, id string) (*entity.Banner, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	b, err := u.banners.FindByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read banner", err)
	}
	return b, nil
}

func (u *Usecase) Create(ctx context.Context, in entity.Banner) (*entity.Banner, error) {
	in.ID = ""
	if err := normalize(&in); err != nil {
		return nil, err
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		n, err := u.banners.Count(ctx, tx)
		if err != nil {
			return internal(ctx, "failed to count banners", err)
		}
		if n >= MaxBanners {
			return apperror.New(apperror.BannerLimitReached, "too many banners").
				WithDetails(map[string]string{"max": "30"})
		}
		in.SortOrder = int(n)
		if err := u.banners.Create(ctx, tx, &in); err != nil {
			return internal(ctx, "failed to save banner", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, in.ID)
}

func (u *Usecase) Update(ctx context.Context, in entity.Banner) (*entity.Banner, error) {
	if !validID(in.ID) {
		return nil, errNotFound()
	}
	if err := normalize(&in); err != nil {
		return nil, err
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		cur, err := u.banners.FindByID(ctx, in.ID, tx)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound()
		}
		if err != nil {
			return internal(ctx, "failed to read banner", err)
		}
		in.SortOrder = cur.SortOrder
		if err := u.banners.Update(ctx, tx, &in); err != nil {
			return internal(ctx, "failed to save banner", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, in.ID)
}

func (u *Usecase) Reorder(ctx context.Context, ids []string) ([]entity.Banner, error) {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		all, err := u.banners.FindAll(ctx)
		if err != nil {
			return internal(ctx, "failed to list banners", err)
		}
		known := make(map[string]bool, len(all))
		for _, b := range all {
			known[b.ID] = true
		}
		if len(ids) != len(all) {
			return invalid("ids", "must list every banner once")
		}
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if !known[id] || seen[id] {
				return invalid("ids", "must list every banner once")
			}
			seen[id] = true
		}
		for i, id := range ids {
			if err := u.banners.SetSortOrder(ctx, tx, id, i); err != nil {
				return internal(ctx, "failed to reorder banners", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.List(ctx)
}

func (u *Usecase) Delete(ctx context.Context, id string) error {
	if !validID(id) {
		return errNotFound()
	}
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.banners.FindByID(ctx, id, tx); errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound()
		} else if err != nil {
			return internal(ctx, "failed to read banner", err)
		}
		if err := u.banners.Delete(ctx, tx, id); err != nil {
			return internal(ctx, "failed to delete banner", err)
		}
		return nil
	})
}

// normalize trims and checks a banner and its translations.
func normalize(b *entity.Banner) error {
	b.Title = strings.TrimSpace(b.Title)
	if b.Title == "" || utf8.RuneCountInString(b.Title) > maxTitleLen {
		return invalid("title", "required, at most 100 characters")
	}
	b.ImageURL = strings.TrimSpace(b.ImageURL)
	if !imageURL(b.ImageURL) {
		return invalid("image_url", "must be an http(s) url")
	}
	b.MobileImageURL = optional(b.MobileImageURL)
	if b.MobileImageURL != nil && !imageURL(*b.MobileImageURL) {
		return invalid("mobile_image_url", "must be an http(s) url")
	}
	b.LinkURL = optional(b.LinkURL)
	if b.LinkURL != nil && !linkURL(*b.LinkURL) {
		return invalid("link_url", "must be a path starting with / or an http(s) url")
	}
	if b.StartsAt != nil && b.EndsAt != nil && !b.StartsAt.Before(*b.EndsAt) {
		return invalid("ends_at", "must be after starts_at")
	}

	out := make(map[string]entity.BannerTranslation, len(b.Translations))
	for loc, t := range b.Translations {
		if !locale.IsTranslated(loc) {
			return invalid("translations."+loc, "unsupported language")
		}
		prefix := "translations." + loc + "."
		t.Title = strings.TrimSpace(t.Title)
		t.ImageURL = strings.TrimSpace(t.ImageURL)
		t.MobileImageURL = strings.TrimSpace(t.MobileImageURL)
		if t == (entity.BannerTranslation{}) {
			continue
		}
		if utf8.RuneCountInString(t.Title) > maxTitleLen {
			return invalid(prefix+"title", "at most 100 characters")
		}
		if t.ImageURL != "" && !imageURL(t.ImageURL) {
			return invalid(prefix+"image_url", "must be an http(s) url")
		}
		if t.MobileImageURL != "" && !imageURL(t.MobileImageURL) {
			return invalid(prefix+"mobile_image_url", "must be an http(s) url")
		}
		out[loc] = t
	}
	b.Translations = out
	return nil
}

func optional(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

func imageURL(s string) bool {
	return len(s) <= maxURLLen && (strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://"))
}

// linkURL accepts a store path or an http(s) URL. "//host" is refused: browsers
// read it as another site.
func linkURL(s string) bool {
	if len(s) > maxURLLen || strings.ContainsAny(s, " \t\r\n\\") {
		return false
	}
	if strings.HasPrefix(s, "/") {
		return !strings.HasPrefix(s, "//")
	}
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

func errNotFound() error { return apperror.New(apperror.BannerNotFound, "banner not found") }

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
