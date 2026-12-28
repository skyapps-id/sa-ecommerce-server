package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
)

type BannerRequest struct {
	// Title is also the image's alt text.
	Title          string  `json:"title" validate:"required,max=100"`
	ImageURL       string  `json:"image_url" validate:"required,max=1000"`
	MobileImageURL *string `json:"mobile_image_url" validate:"omitempty,max=1000"`
	// LinkURL is a store path such as /categories/sepatu, or an http(s) URL.
	LinkURL *string `json:"link_url" validate:"omitempty,max=1000"`
	// IsActive defaults to true.
	IsActive *bool `json:"is_active"`
	// StartsAt and EndsAt are RFC 3339 times; null leaves that side open.
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	// Translations by language other than id, e.g. {"en": {...}}; empty
	// fields fall back to id.
	Translations map[string]BannerTranslationRequest `json:"translations"`
}

type BannerTranslationRequest struct {
	Title          string `json:"title" validate:"max=100"`
	ImageURL       string `json:"image_url" validate:"max=1000"`
	MobileImageURL string `json:"mobile_image_url" validate:"max=1000"`
}

func (r BannerRequest) Entity(id string) entity.Banner {
	active := true
	if r.IsActive != nil {
		active = *r.IsActive
	}
	tr := make(map[string]entity.BannerTranslation, len(r.Translations))
	for loc, t := range r.Translations {
		tr[loc] = entity.BannerTranslation{Title: t.Title, ImageURL: t.ImageURL, MobileImageURL: t.MobileImageURL}
	}
	return entity.Banner{ID: id, Title: r.Title, ImageURL: r.ImageURL, MobileImageURL: r.MobileImageURL,
		LinkURL: r.LinkURL, IsActive: active, StartsAt: r.StartsAt, EndsAt: r.EndsAt, Translations: tr}
}

type BannerReorderRequest struct {
	// IDs lists every banner, in the new order.
	IDs []string `json:"ids" validate:"required,max=100"`
}

type BannerTranslationResponse struct {
	Title          string `json:"title"`
	ImageURL       string `json:"image_url"`
	MobileImageURL string `json:"mobile_image_url"`
}

type BannerResponse struct {
	ID             string  `json:"id"`
	Title          string  `json:"title"`
	ImageURL       string  `json:"image_url"`
	MobileImageURL *string `json:"mobile_image_url"`
	LinkURL        *string `json:"link_url"`
	IsActive       bool    `json:"is_active"`
	// IsLive says whether the storefront shows it now: active and in schedule.
	IsLive       bool                                 `json:"is_live"`
	SortOrder    int                                  `json:"sort_order"`
	StartsAt     *string                              `json:"starts_at"`
	EndsAt       *string                              `json:"ends_at"`
	Translations map[string]BannerTranslationResponse `json:"translations"`
	CreatedAt    string                               `json:"created_at"`
	UpdatedAt    string                               `json:"updated_at"`
}

func formatTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

func ToBannerResponse(b *entity.Banner) BannerResponse {
	tr := make(map[string]BannerTranslationResponse, len(b.Translations))
	for loc, t := range b.Translations {
		tr[loc] = BannerTranslationResponse{Title: t.Title, ImageURL: t.ImageURL, MobileImageURL: t.MobileImageURL}
	}
	return BannerResponse{
		ID:             b.ID,
		Title:          b.Title,
		ImageURL:       b.ImageURL,
		MobileImageURL: b.MobileImageURL,
		LinkURL:        b.LinkURL,
		IsActive:       b.IsActive,
		IsLive:         b.LiveAt(clock.Now()),
		SortOrder:      b.SortOrder,
		StartsAt:       formatTime(b.StartsAt),
		EndsAt:         formatTime(b.EndsAt),
		Translations:   tr,
		CreatedAt:      b.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:      b.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

type BannerListResponse struct {
	List []BannerResponse `json:"list"`
}

func ToBannerListResponse(items []entity.Banner) BannerListResponse {
	out := BannerListResponse{List: make([]BannerResponse, len(items))}
	for i := range items {
		out.List[i] = ToBannerResponse(&items[i])
	}
	return out
}

// Storefront

// PublicBannerResponse is a live banner in the requested language.
type PublicBannerResponse struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	ImageURL string `json:"image_url"`
	// MobileImageURL is null when the desktop image serves phones too.
	MobileImageURL *string `json:"mobile_image_url"`
	LinkURL        *string `json:"link_url"`
}

type PublicBannerListResponse struct {
	List []PublicBannerResponse `json:"list"`
}

func ToPublicBannerListResponse(items []entity.Banner, loc string) PublicBannerListResponse {
	out := PublicBannerListResponse{List: make([]PublicBannerResponse, len(items))}
	for i := range items {
		b := items[i].Localized(loc)
		out.List[i] = PublicBannerResponse{ID: b.ID, Title: b.Title, ImageURL: b.ImageURL,
			MobileImageURL: b.MobileImageURL, LinkURL: b.LinkURL}
	}
	return out
}
