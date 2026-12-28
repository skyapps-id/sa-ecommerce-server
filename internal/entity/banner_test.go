package entity

import (
	"testing"
	"time"
)

func TestBannerLiveAt(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	before, after := now.Add(-time.Hour), now.Add(time.Hour)
	cases := []struct {
		name       string
		active     bool
		start, end *time.Time
		want       bool
	}{
		{"active, no schedule", true, nil, nil, true},
		{"inactive", false, nil, nil, false},
		{"started", true, &before, nil, true},
		{"starts exactly now", true, &now, nil, true},
		{"not started", true, &after, nil, false},
		{"ends later", true, nil, &after, true},
		{"ends exactly now", true, nil, &now, false},
		{"ended", true, &before, &before, false},
	}
	for _, tc := range cases {
		b := Banner{IsActive: tc.active, StartsAt: tc.start, EndsAt: tc.end}
		if got := b.LiveAt(now); got != tc.want {
			t.Errorf("%s: LiveAt = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestBannerLocalized(t *testing.T) {
	mobile := "https://cdn/id-m.webp"
	b := Banner{Title: "Diskon", ImageURL: "https://cdn/id.webp", MobileImageURL: &mobile}

	if got := b.Localized("en"); got.Title != "Diskon" || got.ImageURL != b.ImageURL {
		t.Errorf("no translation: %+v", got)
	}

	b.Translations = map[string]BannerTranslation{"en": {Title: "Sale"}}
	got := b.Localized("en")
	if got.Title != "Sale" || got.ImageURL != b.ImageURL || got.MobileImageURL != &mobile {
		t.Errorf("title only: %+v", got)
	}

	// A translated desktop image drops the untranslated phone image.
	b.Translations = map[string]BannerTranslation{"en": {ImageURL: "https://cdn/en.webp"}}
	got = b.Localized("en")
	if got.Title != "Diskon" || got.ImageURL != "https://cdn/en.webp" || got.MobileImageURL != nil {
		t.Errorf("image only: %+v", got)
	}
}
