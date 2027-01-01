package entity

import "testing"

func TestNormalizeShopLinks(t *testing.T) {
	out, field, _ := NormalizeShopLinks(map[string]string{"shopee": " shopee.co.id/Kaos-i.1.2?sp=3 "})
	if l := SortedShopLinks(out); field != "" || len(l) != 1 || l[0] != (ShopLink{Shop: "shopee", URL: "https://shopee.co.id/Kaos-i.1.2?sp=3"}) {
		t.Fatalf("links = %v, field %q", l, field)
	}
	if out, _, _ := NormalizeShopLinks(map[string]string{"shopee": "http://id.shp.ee/abc"}); out["shopee"] != "https://id.shp.ee/abc" {
		t.Errorf("short link = %v", out)
	}
	if out, field, _ := NormalizeShopLinks(map[string]string{"shopee": "  "}); field != "" || len(out) != 0 {
		t.Errorf("empty link = %v, field %q", out, field)
	}
	for _, bad := range []string{"https://tokopedia.com/a/b", "https://evilshopee.co.id/a", "https://shopee.co.id.evil.com/a",
		"https://shopee.co.id@evil.com/a", "https://u@shopee.co.id/a", "javascript:alert(1)", "https://shopee.co.id/", "kaos polos"} {
		if _, field, _ := NormalizeShopLinks(map[string]string{"shopee": bad}); field != "shop_links.shopee" {
			t.Errorf("%q was accepted, field %q", bad, field)
		}
	}
	if _, field, _ := NormalizeShopLinks(map[string]string{"amazon": "https://amazon.com/x"}); field != "shop_links" {
		t.Errorf("unknown shop: field %q", field)
	}
}
