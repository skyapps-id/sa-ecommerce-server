package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
)

type memSettings map[string][]byte

func (m memSettings) Get(_ context.Context, key string, dst any) (bool, error) {
	b, ok := m[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(b, dst)
}

func (m memSettings) Put(_ context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	m[key] = b
	return err
}

func fieldOf(err error) string {
	var e *apperror.AppError
	if errors.As(err, &e) {
		for k := range e.Details {
			return k
		}
	}
	return ""
}

func TestProfileDefaultsUntilSaved(t *testing.T) {
	u, ctx := NewUsecase(memSettings{}), context.Background()
	p, err := u.Profile(ctx)
	if err != nil || p.Name != "SA Store" || p.Localized("en").Tagline != "Everyday shopping, fast and safe" {
		t.Fatalf("default = %+v, %v", p, err)
	}
	if _, err := u.SaveProfile(ctx, entity.StoreProfile{
		Name: "  Toko Budi ", Email: " Halo@Budi.ID", WhatsApp: "0812-3456-789",
		ThemeColor: " BE123C", HeaderColor: "brand", FooterColor: "0F172A", Instagram: "@tokobudi", TikTok: "tiktok.com/@budi", Tagline: "Murah",
		Translations: map[string]entity.StoreProfileTranslation{"en": {Tagline: "  "}},
	}); err != nil {
		t.Fatal(err)
	}
	p, _ = u.Profile(ctx)
	if p.Name != "Toko Budi" || p.Email != "halo@budi.id" || p.WhatsApp != "08123456789" {
		t.Errorf("not tidied: %+v", p)
	}
	if p.ThemeColor != "#be123c" || p.HeaderColor != "brand" || p.FooterColor != "#0f172a" {
		t.Errorf("colours = %q, %q, %q", p.ThemeColor, p.HeaderColor, p.FooterColor)
	}
	if p.Instagram != "https://www.instagram.com/tokobudi" || p.TikTok != "https://tiktok.com/@budi" {
		t.Errorf("social = %q, %q", p.Instagram, p.TikTok)
	}
	// A cleared text stays cleared; an empty translation falls back.
	if p.Description != "" || len(p.Translations) != 0 || p.Localized("en").Tagline != "Murah" {
		t.Errorf("texts = %+v", p)
	}
}

func TestSaveProfileRefuses(t *testing.T) {
	ok := entity.StoreProfile{Name: "Toko"}
	for field, change := range map[string]func(*entity.StoreProfile){
		"name":            func(p *entity.StoreProfile) { p.Name = " " },
		"logo_url":        func(p *entity.StoreProfile) { p.LogoURL = "javascript:alert(1)" },
		"icon_url":        func(p *entity.StoreProfile) { p.IconURL = "/icon.png" },
		"theme_color":     func(p *entity.StoreProfile) { p.ThemeColor = "#fff;}body{" },
		"header_color":    func(p *entity.StoreProfile) { p.HeaderColor = "white" },
		"footer_color":    func(p *entity.StoreProfile) { p.FooterColor = "#12" },
		"email":           func(p *entity.StoreProfile) { p.Email = "budi" },
		"whatsapp":        func(p *entity.StoreProfile) { p.WhatsApp = "halo" },
		"instagram":       func(p *entity.StoreProfile) { p.Instagram = "https://evil.com/instagram.com" },
		"facebook":        func(p *entity.StoreProfile) { p.Facebook = "facebook.com" },
		"youtube":         func(p *entity.StoreProfile) { p.YouTube = "https://notyoutube.com/x" },
		"description":     func(p *entity.StoreProfile) { p.Description = strings.Repeat("a", 301) },
		"translations.fr": func(p *entity.StoreProfile) { p.Translations = map[string]entity.StoreProfileTranslation{"fr": {}} },
	} {
		p := ok
		change(&p)
		if _, err := NewUsecase(memSettings{}).SaveProfile(context.Background(), p); fieldOf(err) != field {
			t.Errorf("%s: err = %v", field, err)
		}
	}
}

func TestSaveSEO(t *testing.T) {
	u, ctx := NewUsecase(memSettings{}), context.Background()
	const token = "abcDEF123_-abcDEF123"
	s, err := u.SaveSEO(ctx, entity.StoreSEO{Title: " Toko ", Hidden: true,
		GoogleVerification: `<meta name="google-site-verification" content="` + token + `" />`})
	if err != nil || s.GoogleVerification != token || s.Title != "Toko" || !s.Hidden {
		t.Fatalf("seo = %+v, %v", s, err)
	}
	if _, err := u.SaveSEO(ctx, entity.StoreSEO{GoogleVerification: `"><script>`}); fieldOf(err) != "google_verification" {
		t.Errorf("bad token: %v", err)
	}
	if _, err := u.SaveSEO(ctx, entity.StoreSEO{ImageURL: "ftp://x/y.png"}); fieldOf(err) != "image_url" {
		t.Errorf("bad image: %v", err)
	}
}

func TestStorefront(t *testing.T) {
	u, ctx := NewUsecase(memSettings{}), context.Background()
	if s, err := u.Storefront(ctx); err != nil || s.CatalogMode || !s.ShowShopLinks || u.TakesOrders(ctx) != nil {
		t.Fatalf("default = %+v, %v", s, err)
	}
	if _, err := u.SaveStorefront(ctx, entity.StorefrontSettings{CatalogMode: true}); err != nil {
		t.Fatal(err)
	}
	if s, err := u.Storefront(ctx); err != nil || !s.CatalogMode || s.ShowShopLinks {
		t.Fatalf("saved = %+v, %v", s, err)
	}
	var e *apperror.AppError
	if err := u.TakesOrders(ctx); !errors.As(err, &e) || e.BizCode != apperror.CatalogMode {
		t.Errorf("catalog mode: err = %v", err)
	}
}
