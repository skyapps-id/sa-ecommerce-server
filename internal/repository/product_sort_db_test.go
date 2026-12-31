package repository_test

import (
	"context"
	"slices"
	"testing"

	"sa-ecommerce/server/internal/entity"
	repobranch "sa-ecommerce/server/internal/repository/branch"
	repoproduct "sa-ecommerce/server/internal/repository/product"
	"sa-ecommerce/server/internal/utils"
)

// Price and discount orders pick the page first and read its rows after: the
// two must agree on prices, flash prices and filters.
func TestProductSorts(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	category := utils.NewID()
	exec(`INSERT INTO categories (id, name, slug) VALUES (?, 'Kaos', 'kaos')`, category)
	type variant struct {
		price, compare int
		active         bool
	}
	ids := map[string]string{}
	variants := map[string][]string{}
	n := 0
	product := func(slug, status string, vs ...variant) {
		id := utils.NewID()
		ids[slug] = id
		n++
		exec(`INSERT INTO products (id, category_id, name, slug, status, created_at) VALUES (?, ?, ?, ?, ?, now() + ? * interval '1 second')`,
			id, category, slug, slug, status, n)
		for i, v := range vs {
			vid, name := utils.NewID(), string(rune('a'+i))
			variants[slug] = append(variants[slug], vid)
			exec(`INSERT INTO product_variants (id, product_id, sku, price, compare_at_price, weight_gram, is_active, sort_order, options, uom_id)
VALUES (?, ?, ?, ?, NULLIF(?, 0), 200, ?, ?, ?, (SELECT id FROM units_of_measure LIMIT 1))`,
				vid, id, slug+name, v.price, v.compare, v.active, i, `{"n":"`+name+`"}`)
		}
	}
	product("plain", "active", variant{30000, 0, true})
	// The cheapest variant counts, not the one with the bigger discount.
	product("two", "active", variant{50000, 100000, true}, variant{40000, 50000, true})
	product("half", "active", variant{60000, 120000, true})
	// An inactive variant is not for sale, however cheap.
	product("hidden", "active", variant{1000, 90000, false}, variant{70000, 0, true})
	product("flash", "active", variant{100000, 0, true})
	product("draft", "draft", variant{5000, 10000, true})
	product("none", "active", variant{2000, 0, false})
	sale := utils.NewID()
	exec(`INSERT INTO flash_sales (id, title, starts_at, ends_at, is_active) VALUES (?, 'F', now() - interval '1 hour', now() + interval '1 hour', true)`, sale)
	exec(`INSERT INTO flash_sale_items (id, flash_sale_id, variant_id, flash_price, quota) VALUES (?, ?, ?, 10000, 5)`,
		utils.NewID(), sale, variants["flash"][0])
	exec(`UPDATE branches SET city = 'Bandung' WHERE is_hq`)
	for _, slug := range []string{"two", "flash"} {
		exec(`INSERT INTO stock_balances (id, variant_id, warehouse_id, qty_on_hand)
SELECT ?, ?, w.id, 3 FROM warehouses w JOIN branches b ON b.id = w.branch_id WHERE b.is_hq AND w.is_online`, utils.NewID(), variants[slug][0])
	}

	repo := repoproduct.NewRepository(db)
	for name, c := range map[string]struct {
		f    entity.ProductFilter
		want []string
	}{
		"newest":            {entity.ProductFilter{PublicOnly: true}, []string{"flash", "hidden", "half", "two", "plain"}},
		"cheapest":          {entity.ProductFilter{PublicOnly: true, Sort: entity.SortPriceAsc}, []string{"flash", "plain", "two", "half", "hidden"}},
		"dearest":           {entity.ProductFilter{PublicOnly: true, Sort: entity.SortPriceDesc}, []string{"hidden", "half", "two", "plain", "flash"}},
		"discount":          {entity.ProductFilter{PublicOnly: true, Sort: entity.SortDiscount}, []string{"flash", "half", "two", "hidden", "plain"}},
		"on sale":           {entity.ProductFilter{PublicOnly: true, OnSale: true}, []string{"flash", "half", "two"}},
		"place by price":    {entity.ProductFilter{PublicOnly: true, Place: "Bandung", Sort: entity.SortPriceDesc}, []string{"two", "flash"}},
		"search and filter": {entity.ProductFilter{PublicOnly: true, Search: "A", CategoryID: category, Sort: entity.SortPriceAsc}, []string{"flash", "plain", "half"}},
		// The admin sees every product at its own price; one that sells nothing counts as 0.
		"admin": {entity.ProductFilter{Sort: entity.SortPriceAsc}, []string{"none", "draft", "plain", "two", "half", "hidden", "flash"}},
	} {
		// Page by page, so that no product is skipped or repeated.
		var got []string
		c.f.Limit = 2
		for c.f.Page = 1; ; c.f.Page++ {
			out, err := repo.FindAll(ctx, c.f)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for _, p := range out.Items {
				got = append(got, p.Slug)
				if p.Slug == "flash" && c.f.PublicOnly && (p.PriceMin.IntPart() != 10000 || p.Available != 3) {
					t.Errorf("%s: flash costs %s with %d left", name, p.PriceMin, p.Available)
				}
			}
			if !out.HasMore {
				break
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}

	stocked, err := repobranch.NewRepository(db).Stocked(ctx, []string{ids["two"], ids["plain"]})
	if err != nil || len(stocked) != 1 || stocked[0].VariantID != variants["two"][0] {
		t.Errorf("stocked = %v, %v", stocked, err)
	}
}
