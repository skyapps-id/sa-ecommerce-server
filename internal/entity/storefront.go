package entity

import (
	"net/url"
	"strings"
)

// StorefrontSettings is how the website sells (RFC 0013). It is one JSON
// document in store_settings.
type StorefrontSettings struct {
	// CatalogMode shows the products without taking orders: no cart, no
	// checkout. Orders already placed go on as usual.
	CatalogMode bool `json:"catalog_mode"`
	// ShowShopLinks shows each product's links to other online shops.
	ShowShopLinks bool `json:"show_shop_links"`
}

// DefaultStorefrontSettings is used until the admin saves their own.
func DefaultStorefrontSettings() StorefrontSettings {
	return StorefrontSettings{ShowShopLinks: true}
}

// Shops are the online shops a product can link to, in the order shown. Only
// Shopee for now; another one needs its code here and its domains below.
var Shops = []string{"shopee"}

// shopHosts are each shop's own domains, its short links included.
var shopHosts = map[string][]string{
	"shopee": {"shopee.co.id", "shp.ee"},
}

const maxShopLinkLen = 1000

// ShopLink is a product's page in one online shop.
type ShopLink struct {
	Shop string
	URL  string
}

// SortedShopLinks lists the links in the order of Shops.
func SortedShopLinks(links map[string]string) []ShopLink {
	out := []ShopLink{}
	for _, s := range Shops {
		if u := links[s]; u != "" {
			out = append(out, ShopLink{Shop: s, URL: u})
		}
	}
	return out
}

// NormalizeShopLinks tidies the links by shop and drops empty ones. A link must
// be on the shop's own host, so a typo can't send shoppers elsewhere. A problem
// comes back as the field, like shop_links.shopee, and reason.
func NormalizeShopLinks(links map[string]string) (out map[string]string, field, reason string) {
	out = map[string]string{}
	for shop, raw := range links {
		hosts, ok := shopHosts[shop]
		if !ok {
			return nil, "shop_links", "unknown shop"
		}
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		u, ok := shopURL(raw, hosts)
		if !ok {
			return nil, "shop_links." + shop, "must be a " + hosts[0] + " product link"
		}
		out[shop] = u
	}
	return out, "", ""
}

func shopURL(s string, hosts []string) (string, bool) {
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	if len(s) > maxShopLinkLen || strings.ContainsAny(s, " \t\r\n\\\"'<>") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" {
		return "", false
	}
	if strings.Trim(u.Path, "/") == "" {
		return "", false
	}
	h := strings.ToLower(u.Hostname())
	for _, host := range hosts {
		if h == host || strings.HasSuffix(h, "."+host) {
			u.Scheme = "https"
			return u.String(), true
		}
	}
	return "", false
}
