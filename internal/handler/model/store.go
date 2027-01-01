package model

import "sa-ecommerce/server/internal/entity"

type StoreProfileTranslation struct {
	Tagline     string `json:"tagline"`
	Description string `json:"description"`
	Hours       string `json:"hours"`
}

// StoreProfileBody is both the request and the response (RFC 0013). Empty
// strings mean "not set".
type StoreProfileBody struct {
	Name    string `json:"name"`
	LogoURL string `json:"logo_url"`
	// ShowName keeps the name beside the logo.
	ShowName bool   `json:"show_name"`
	IconURL  string `json:"icon_url"`
	// ThemeColor is #rrggbb; empty uses the built-in colour.
	ThemeColor string `json:"theme_color"`
	// HeaderColor and FooterColor are empty (light), "brand", "deep" or #rrggbb.
	HeaderColor string `json:"header_color"`
	FooterColor string `json:"footer_color"`
	Tagline     string `json:"tagline"`
	Description string `json:"description"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	WhatsApp    string `json:"whatsapp"`
	Address     string `json:"address"`
	Hours       string `json:"hours"`
	// Social fields take a username or a link and return the full link.
	Instagram string `json:"instagram"`
	Facebook  string `json:"facebook"`
	TikTok    string `json:"tiktok"`
	YouTube   string `json:"youtube"`
	// Translations by language other than id; empty fields fall back to id.
	Translations map[string]StoreProfileTranslation `json:"translations"`
}

func (b StoreProfileBody) Entity() entity.StoreProfile {
	tr := make(map[string]entity.StoreProfileTranslation, len(b.Translations))
	for loc, t := range b.Translations {
		tr[loc] = entity.StoreProfileTranslation(t)
	}
	return entity.StoreProfile{Name: b.Name, LogoURL: b.LogoURL, ShowName: b.ShowName, IconURL: b.IconURL, ThemeColor: b.ThemeColor, HeaderColor: b.HeaderColor, FooterColor: b.FooterColor,
		Tagline: b.Tagline, Description: b.Description, Email: b.Email, Phone: b.Phone, WhatsApp: b.WhatsApp,
		Address: b.Address, Hours: b.Hours, Instagram: b.Instagram, Facebook: b.Facebook, TikTok: b.TikTok,
		YouTube: b.YouTube, Translations: tr}
}

func ToStoreProfileBody(p *entity.StoreProfile) StoreProfileBody {
	tr := make(map[string]StoreProfileTranslation, len(p.Translations))
	for loc, t := range p.Translations {
		tr[loc] = StoreProfileTranslation(t)
	}
	return StoreProfileBody{Name: p.Name, LogoURL: p.LogoURL, ShowName: p.ShowName, IconURL: p.IconURL, ThemeColor: p.ThemeColor, HeaderColor: p.HeaderColor, FooterColor: p.FooterColor,
		Tagline: p.Tagline, Description: p.Description, Email: p.Email, Phone: p.Phone, WhatsApp: p.WhatsApp,
		Address: p.Address, Hours: p.Hours, Instagram: p.Instagram, Facebook: p.Facebook, TikTok: p.TikTok,
		YouTube: p.YouTube, Translations: tr}
}

// StorefrontSettingsBody is both the request and the response.
type StorefrontSettingsBody struct {
	// CatalogMode shows the products without taking orders.
	CatalogMode bool `json:"catalog_mode"`
	// ShowShopLinks shows each product's links to other online shops.
	ShowShopLinks bool `json:"show_shop_links"`
}

type StoreSEOTranslation struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// StoreSEOBody is both the request and the response.
type StoreSEOBody struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	ImageURL    string `json:"image_url"`
	// GoogleVerification takes the code or the whole meta tag, and returns the code.
	GoogleVerification string `json:"google_verification"`
	// Hidden asks search engines to leave the whole store out.
	Hidden       bool                           `json:"hidden"`
	Translations map[string]StoreSEOTranslation `json:"translations"`
}

func (b StoreSEOBody) Entity() entity.StoreSEO {
	tr := make(map[string]entity.StoreSEOTranslation, len(b.Translations))
	for loc, t := range b.Translations {
		tr[loc] = entity.StoreSEOTranslation(t)
	}
	return entity.StoreSEO{Title: b.Title, Description: b.Description, ImageURL: b.ImageURL,
		GoogleVerification: b.GoogleVerification, Hidden: b.Hidden, Translations: tr}
}

func ToStoreSEOBody(s *entity.StoreSEO) StoreSEOBody {
	tr := make(map[string]StoreSEOTranslation, len(s.Translations))
	for loc, t := range s.Translations {
		tr[loc] = StoreSEOTranslation(t)
	}
	return StoreSEOBody{Title: s.Title, Description: s.Description, ImageURL: s.ImageURL,
		GoogleVerification: s.GoogleVerification, Hidden: s.Hidden, Translations: tr}
}

// Storefront

type PublicStoreSEO struct {
	Title              string `json:"title"`
	Description        string `json:"description"`
	ImageURL           string `json:"image_url"`
	GoogleVerification string `json:"google_verification"`
	Hidden             bool   `json:"hidden"`
}

// PublicStoreResponse is the store in the requested language.
type PublicStoreResponse struct {
	Name     string `json:"name"`
	LogoURL  string `json:"logo_url"`
	ShowName bool   `json:"show_name"`
	IconURL  string `json:"icon_url"`
	// ThemeColor is #rrggbb; empty means the built-in colour.
	ThemeColor string `json:"theme_color"`
	// HeaderColor and FooterColor are empty (light), "brand", "deep" or #rrggbb.
	HeaderColor string         `json:"header_color"`
	FooterColor string         `json:"footer_color"`
	Tagline     string         `json:"tagline"`
	Description string         `json:"description"`
	Email       string         `json:"email"`
	Phone       string         `json:"phone"`
	WhatsApp    string         `json:"whatsapp"`
	Address     string         `json:"address"`
	Hours       string         `json:"hours"`
	Instagram   string         `json:"instagram"`
	Facebook    string         `json:"facebook"`
	TikTok      string         `json:"tiktok"`
	YouTube     string         `json:"youtube"`
	SEO         PublicStoreSEO `json:"seo"`
	// Places are the cities to filter products by; empty while there is only one.
	Places []string `json:"places"`
	// CatalogMode: the website shows products but takes no orders.
	CatalogMode bool `json:"catalog_mode"`
}

func ToPublicStoreResponse(profile *entity.StoreProfile, seo *entity.StoreSEO, front *entity.StorefrontSettings, places []string, loc string) PublicStoreResponse {
	p, s := profile.Localized(loc), seo.Localized(loc)
	return PublicStoreResponse{Name: p.Name, LogoURL: p.LogoURL, ShowName: p.ShowName, IconURL: p.IconURL, ThemeColor: p.ThemeColor, HeaderColor: p.HeaderColor, FooterColor: p.FooterColor,
		Tagline: p.Tagline, Description: p.Description, Email: p.Email, Phone: p.Phone, WhatsApp: p.WhatsApp,
		Address: p.Address, Hours: p.Hours, Instagram: p.Instagram, Facebook: p.Facebook, TikTok: p.TikTok,
		YouTube: p.YouTube, CatalogMode: front.CatalogMode, Places: append([]string{}, places...),
		SEO: PublicStoreSEO{Title: s.Title, Description: s.Description, ImageURL: s.ImageURL,
			GoogleVerification: s.GoogleVerification, Hidden: s.Hidden}}
}
