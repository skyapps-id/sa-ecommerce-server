// Package store keeps the store's identity and SEO settings (RFC 0013).
package store

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.StoreUsecase = (*Usecase)(nil)

const (
	profileKey = "store"
	seoKey     = "seo"
	frontKey   = "storefront"

	maxNameLen        = 60
	maxTaglineLen     = 100
	maxDescriptionLen = 300
	maxAddressLen     = 300
	maxHoursLen       = 100
	maxSEOTitleLen    = 100
	maxURLLen         = 1000
)

type Usecase struct {
	settings repository.SettingsRepository
}

func NewUsecase(settings repository.SettingsRepository) *Usecase {
	return &Usecase{settings: settings}
}

func (u *Usecase) Profile(ctx context.Context) (*entity.StoreProfile, error) {
	var p entity.StoreProfile
	found, err := u.settings.Get(ctx, profileKey, &p)
	if err != nil {
		return nil, internal(ctx, "failed to read store profile", err)
	}
	if !found {
		p = entity.DefaultStoreProfile()
	}
	return &p, nil
}

func (u *Usecase) SaveProfile(ctx context.Context, p entity.StoreProfile) (*entity.StoreProfile, error) {
	if err := cleanProfile(&p); err != nil {
		return nil, err
	}
	if err := u.settings.Put(ctx, profileKey, p); err != nil {
		return nil, internal(ctx, "failed to save store profile", err)
	}
	return &p, nil
}

func (u *Usecase) SEO(ctx context.Context) (*entity.StoreSEO, error) {
	var s entity.StoreSEO
	if _, err := u.settings.Get(ctx, seoKey, &s); err != nil {
		return nil, internal(ctx, "failed to read SEO settings", err)
	}
	return &s, nil
}

func (u *Usecase) SaveSEO(ctx context.Context, s entity.StoreSEO) (*entity.StoreSEO, error) {
	if err := cleanSEO(&s); err != nil {
		return nil, err
	}
	if err := u.settings.Put(ctx, seoKey, s); err != nil {
		return nil, internal(ctx, "failed to save SEO settings", err)
	}
	return &s, nil
}

func (u *Usecase) Storefront(ctx context.Context) (*entity.StorefrontSettings, error) {
	s := entity.DefaultStorefrontSettings()
	if _, err := u.settings.Get(ctx, frontKey, &s); err != nil {
		return nil, internal(ctx, "failed to read storefront settings", err)
	}
	return &s, nil
}

func (u *Usecase) SaveStorefront(ctx context.Context, s entity.StorefrontSettings) (*entity.StorefrontSettings, error) {
	if err := u.settings.Put(ctx, frontKey, s); err != nil {
		return nil, internal(ctx, "failed to save storefront settings", err)
	}
	return &s, nil
}

// TakesOrders fails with CATALOG_MODE while the website only shows products.
func (u *Usecase) TakesOrders(ctx context.Context) error {
	s, err := u.Storefront(ctx)
	if err != nil {
		return err
	}
	if s.CatalogMode {
		return apperror.New(apperror.CatalogMode, "the store takes no orders on the website")
	}
	return nil
}

// text is a field to trim and cap.
type text struct {
	key string
	v   *string
	max int
}

func cleanTexts(fields ...text) error {
	for _, f := range fields {
		*f.v = strings.TrimSpace(*f.v)
		if utf8.RuneCountInString(*f.v) > f.max {
			return invalid(f.key, fmt.Sprintf("at most %d characters", f.max))
		}
	}
	return nil
}

func cleanProfile(p *entity.StoreProfile) error {
	if err := cleanTexts(
		text{"name", &p.Name, maxNameLen}, text{"tagline", &p.Tagline, maxTaglineLen},
		text{"description", &p.Description, maxDescriptionLen},
		text{"address", &p.Address, maxAddressLen}, text{"hours", &p.Hours, maxHoursLen},
	); err != nil {
		return err
	}
	if p.Name == "" {
		return invalid("name", "required")
	}
	for _, f := range []struct {
		key string
		v   *string
	}{{"logo_url", &p.LogoURL}, {"icon_url", &p.IconURL}} {
		if err := cleanImage(f.key, f.v); err != nil {
			return err
		}
	}

	color, ok := hexColor(p.ThemeColor)
	if !ok {
		return invalid("theme_color", "must be a colour such as #4338ca")
	}
	p.ThemeColor = color
	for _, f := range []struct {
		key string
		v   *string
	}{{"header_color", &p.HeaderColor}, {"footer_color", &p.FooterColor}} {
		// "brand" and "deep" follow the main colour when it changes.
		if *f.v == "brand" || *f.v == "deep" {
			continue
		}
		c, ok := hexColor(*f.v)
		if !ok {
			return invalid(f.key, "must be brand, deep or a colour such as #4338ca")
		}
		*f.v = c
	}

	if p.Email = strings.TrimSpace(p.Email); p.Email != "" {
		e, ok := contact.NormalizeEmail(p.Email)
		if !ok {
			return invalid("email", "must be an email address")
		}
		p.Email = e
	}
	for _, f := range []struct {
		key string
		v   *string
	}{{"phone", &p.Phone}, {"whatsapp", &p.WhatsApp}} {
		if *f.v = strings.TrimSpace(*f.v); *f.v == "" {
			continue
		}
		n, ok := contact.NormalizePhone(*f.v)
		if !ok {
			return invalid(f.key, "8 to 15 digits, may start with +")
		}
		*f.v = n
	}
	for _, f := range []struct {
		key, host, handle string
		v                 *string
	}{
		{"instagram", "instagram.com", "https://www.instagram.com/", &p.Instagram},
		{"facebook", "facebook.com", "https://www.facebook.com/", &p.Facebook},
		{"tiktok", "tiktok.com", "https://www.tiktok.com/@", &p.TikTok},
		{"youtube", "youtube.com", "https://www.youtube.com/@", &p.YouTube},
	} {
		v, ok := socialURL(*f.v, f.host, f.handle)
		if !ok {
			return invalid(f.key, "must be a username or a "+f.host+" link")
		}
		*f.v = v
	}

	out := map[string]entity.StoreProfileTranslation{}
	for loc, t := range p.Translations {
		if !locale.IsTranslated(loc) {
			return invalid("translations."+loc, "unsupported language")
		}
		pre := "translations." + loc + "."
		if err := cleanTexts(text{pre + "tagline", &t.Tagline, maxTaglineLen},
			text{pre + "description", &t.Description, maxDescriptionLen},
			text{pre + "hours", &t.Hours, maxHoursLen}); err != nil {
			return err
		}
		if t != (entity.StoreProfileTranslation{}) {
			out[loc] = t
		}
	}
	p.Translations = out
	return nil
}

func cleanSEO(s *entity.StoreSEO) error {
	if err := cleanTexts(text{"title", &s.Title, maxSEOTitleLen},
		text{"description", &s.Description, maxDescriptionLen}); err != nil {
		return err
	}
	if err := cleanImage("image_url", &s.ImageURL); err != nil {
		return err
	}
	token, ok := verificationToken(s.GoogleVerification)
	if !ok {
		return invalid("google_verification", "paste the code or the meta tag from Search Console")
	}
	s.GoogleVerification = token

	out := map[string]entity.StoreSEOTranslation{}
	for loc, t := range s.Translations {
		if !locale.IsTranslated(loc) {
			return invalid("translations."+loc, "unsupported language")
		}
		pre := "translations." + loc + "."
		if err := cleanTexts(text{pre + "title", &t.Title, maxSEOTitleLen},
			text{pre + "description", &t.Description, maxDescriptionLen}); err != nil {
			return err
		}
		if t != (entity.StoreSEOTranslation{}) {
			out[loc] = t
		}
	}
	s.Translations = out
	return nil
}

func cleanImage(key string, v *string) error {
	*v = strings.TrimSpace(*v)
	if *v == "" {
		return nil
	}
	if _, ok := webURL(*v); !ok {
		return invalid(key, "must be an http(s) url")
	}
	return nil
}

func webURL(s string) (*url.URL, bool) {
	if len(s) > maxURLLen || strings.ContainsAny(s, " \t\r\n\\\"'<>") {
		return nil, false
	}
	p, err := url.Parse(s)
	if err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Hostname() == "" {
		return nil, false
	}
	return p, true
}

var colorRe = regexp.MustCompile(`^#?([0-9a-f]{6})$`)

// hexColor tidies "4338CA" to "#4338ca". The front writes it into a style
// sheet, so nothing else may pass.
func hexColor(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "", true
	}
	m := colorRe.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	return "#" + m[1], true
}

var handleRe = regexp.MustCompile(`^@?([A-Za-z0-9._-]{1,60})$`)

// socialURL turns "@toko", "toko" or a link into the account's https URL. A
// link must be on the network's own host, so a typo can't send shoppers elsewhere.
func socialURL(s, host, handleBase string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if !strings.Contains(s, "/") {
		m := handleRe.FindStringSubmatch(s)
		if m == nil || strings.EqualFold(strings.TrimPrefix(m[1], "www."), host) {
			return "", false
		}
		return handleBase + m[1], true
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	p, ok := webURL(s)
	if !ok {
		return "", false
	}
	h := strings.ToLower(p.Hostname())
	if h != host && !strings.HasSuffix(h, "."+host) {
		return "", false
	}
	p.Scheme = "https"
	return p.String(), true
}

var (
	tokenRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{10,100}$`)
	contentRe = regexp.MustCompile(`content\s*=\s*["']([^"']*)["']`)
)

// verificationToken accepts the bare token or the whole meta tag Google shows.
func verificationToken(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if m := contentRe.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	return s, tokenRe.MatchString(s)
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
