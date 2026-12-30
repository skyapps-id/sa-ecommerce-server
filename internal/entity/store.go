package entity

// StoreProfile is who the store is: name, logo, contact and social links
// (RFC 0013). It is one JSON document in store_settings.
type StoreProfile struct {
	Name string `json:"name"`
	// LogoURL replaces the name in the header; with ShowName both appear.
	LogoURL  string `json:"logo_url"`
	ShowName bool   `json:"show_name"`
	// IconURL is the square browser tab icon.
	IconURL string `json:"icon_url"`
	// ThemeColor is the shop's main colour as #rrggbb; empty uses the built-in
	// one. The front derives every other shade from it.
	ThemeColor string `json:"theme_color"`
	// HeaderColor and FooterColor are empty (light), "brand" (the main colour),
	// "deep" (its dark shade) or #rrggbb.
	HeaderColor string `json:"header_color"`
	FooterColor string `json:"footer_color"`
	Tagline     string `json:"tagline"`
	Description string `json:"description"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	WhatsApp    string `json:"whatsapp"`
	Address     string `json:"address"`
	Hours       string `json:"hours"`
	// Social links are full https URLs; empty hides the link.
	Instagram    string                             `json:"instagram"`
	Facebook     string                             `json:"facebook"`
	TikTok       string                             `json:"tiktok"`
	YouTube      string                             `json:"youtube"`
	Translations map[string]StoreProfileTranslation `json:"translations"`
}

type StoreProfileTranslation struct {
	Tagline     string `json:"tagline"`
	Description string `json:"description"`
	Hours       string `json:"hours"`
}

// StoreSEO is how the store looks in search results and shared links.
type StoreSEO struct {
	// Title of the home page; empty uses "name — tagline".
	Title string `json:"title"`
	// Description of pages without their own; empty uses the store description.
	Description string `json:"description"`
	// ImageURL is the social card of pages without their own image.
	ImageURL string `json:"image_url"`
	// GoogleVerification is the google-site-verification token.
	GoogleVerification string `json:"google_verification"`
	// Hidden asks search engines to leave the whole store out.
	Hidden       bool                           `json:"hidden"`
	Translations map[string]StoreSEOTranslation `json:"translations"`
}

type StoreSEOTranslation struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// DefaultStoreProfile is shown until the admin saves their own.
func DefaultStoreProfile() StoreProfile {
	return StoreProfile{
		Name:        "SA Store",
		ShowName:    true,
		Tagline:     "Belanja kebutuhan harian, cepat dan aman",
		Description: "Belanja online produk pilihan dengan harga terbaik, pembayaran aman, dan pengiriman ke seluruh Indonesia.",
		Translations: map[string]StoreProfileTranslation{"en": {
			Tagline:     "Everyday shopping, fast and safe",
			Description: "Shop hand-picked products online at the best prices, with secure payment and delivery across Indonesia.",
		}},
	}
}

// Localized returns the profile in loc; empty fields fall back to the default language.
func (p StoreProfile) Localized(loc string) StoreProfile {
	if t, ok := p.Translations[loc]; ok {
		p.Tagline = pick(t.Tagline, p.Tagline)
		p.Description = pick(t.Description, p.Description)
		p.Hours = pick(t.Hours, p.Hours)
	}
	return p
}

// Localized returns the SEO texts in loc; empty fields fall back to the default language.
func (s StoreSEO) Localized(loc string) StoreSEO {
	if t, ok := s.Translations[loc]; ok {
		s.Title = pick(t.Title, s.Title)
		s.Description = pick(t.Description, s.Description)
	}
	return s
}
