package entity

import "time"

// Banner is a slide of the home page carousel (RFC 0008). Title doubles as the
// image's alt text, so it should say what the image says.
type Banner struct {
	ID             string
	Title          string
	ImageURL       string
	MobileImageURL *string
	// LinkURL is a store path ("/categories/sepatu") or an http(s) URL; nil
	// makes the banner unclickable.
	LinkURL   *string
	IsActive  bool
	SortOrder int
	StartsAt  *time.Time
	EndsAt    *time.Time
	// Translations by language other than the default (RFC 0005); an image
	// with text in it may need its own version.
	Translations map[string]BannerTranslation
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type BannerTranslation struct {
	Title          string `json:"title"`
	ImageURL       string `json:"image_url,omitempty"`
	MobileImageURL string `json:"mobile_image_url,omitempty"`
}

// LiveAt reports whether the banner is shown at t.
func (b Banner) LiveAt(t time.Time) bool {
	return b.IsActive &&
		(b.StartsAt == nil || !t.Before(*b.StartsAt)) &&
		(b.EndsAt == nil || t.Before(*b.EndsAt))
}

// Localized returns the banner with title and images in loc; empty fields
// fall back to the default language.
func (b Banner) Localized(loc string) Banner {
	t, ok := b.Translations[loc]
	if !ok {
		return b
	}
	b.Title = pick(t.Title, b.Title)
	if t.ImageURL != "" {
		b.ImageURL = t.ImageURL
		// A translated desktop image must not pair with an untranslated phone one.
		b.MobileImageURL = nil
	}
	if t.MobileImageURL != "" {
		m := t.MobileImageURL
		b.MobileImageURL = &m
	}
	return b
}
