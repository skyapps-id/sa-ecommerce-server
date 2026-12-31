package repository_test

import (
	"context"
	"testing"

	"sa-ecommerce/server/internal/entity"
	repobranch "sa-ecommerce/server/internal/repository/branch"
	repoproduct "sa-ecommerce/server/internal/repository/product"
	ucbranch "sa-ecommerce/server/internal/usecase/branch"
	"sa-ecommerce/server/internal/utils"
)

func TestProductsOfPlace(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	places := func(want ...string) {
		t.Helper()
		got, err := ucbranch.NewUsecase(repobranch.NewRepository(db), nil).AllPlaces(ctx)
		if err != nil || len(got) != len(want) {
			t.Fatalf("places = %v, %v, want %v", got, err, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("places = %v, want %v", got, want)
			}
		}
	}
	exec(`UPDATE branches SET city = 'Bandung' WHERE is_hq`)
	places()

	online := map[string]string{}
	var hq string
	if err := db.Raw(`SELECT w.id FROM warehouses w JOIN branches b ON b.id = w.branch_id WHERE b.is_hq AND w.is_online`).Row().Scan(&hq); err != nil {
		t.Fatal(err)
	}
	online["Bandung"] = hq
	branch := func(code, name, city string) string {
		id, warehouse := utils.NewID(), utils.NewID()
		exec(`INSERT INTO branches (id, code, name, city, is_active) VALUES (?, ?, ?, ?, true)`, id, code, name, city)
		exec(`INSERT INTO warehouses (id, code, name, branch_id, is_online) VALUES (?, ?, ?, ?, true)`, warehouse, "G-"+code, name, id)
		return warehouse
	}
	online["Jakarta"] = branch("JKT", "Cabang Satu", "Jakarta")
	online["Jakarta 2"] = branch("JKT2", "Cabang Dua", "Jakarta")
	// Without a city, a branch goes by its name.
	online["Solo"] = branch("SLO", "Solo", "")
	places("Bandung", "Jakarta", "Solo")

	category := utils.NewID()
	exec(`INSERT INTO categories (id, name, slug) VALUES (?, 'Kaos', 'kaos')`, category)
	product := func(slug string, active bool, reserved int, at ...string) {
		id, variant := utils.NewID(), utils.NewID()
		exec(`INSERT INTO products (id, category_id, name, slug, status) VALUES (?, ?, ?, ?, 'active')`, id, category, slug, slug)
		for i, v := range []string{variant, utils.NewID()} {
			// The second variant is always for sale, and never in stock.
			exec(`INSERT INTO product_variants (id, product_id, sku, price, weight_gram, is_active, options, uom_id)
VALUES (?, ?, ?, 50000, 200, ?, ?, (SELECT id FROM units_of_measure LIMIT 1))`, v, id, slug+string(rune('a'+i)), active || i == 1, `{"n":"`+string(rune('a'+i))+`"}`)
		}
		for _, p := range at {
			exec(`INSERT INTO stock_balances (id, variant_id, warehouse_id, qty_on_hand, qty_reserved) VALUES (?, ?, ?, 2, ?)`, utils.NewID(), variant, online[p], reserved)
		}
	}
	product("both", true, 0, "Bandung", "Jakarta", "Jakarta 2")
	product("jakarta", true, 1, "Jakarta 2")
	product("solo", true, 0, "Solo")
	product("booked", true, 2, "Jakarta")
	product("inactive", false, 0, "Jakarta")
	product("nowhere", true, 0)

	repo := repoproduct.NewRepository(db)
	for place, want := range map[string][]string{
		"":            {"both", "jakarta", "solo", "booked", "inactive", "nowhere"},
		"Jakarta":     {"both", "jakarta"},
		"Bandung":     {"both"},
		"Solo":        {"solo"},
		"Cabang Satu": nil,
	} {
		out, err := repo.FindAll(ctx, entity.ProductFilter{PublicOnly: true, Place: place, Page: 1, Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, p := range out.Items {
			got[p.Slug] = true
		}
		if len(out.Items) != len(want) {
			t.Errorf("%q: got %v, want %v", place, got, want)
		}
		for _, slug := range want {
			if !got[slug] {
				t.Errorf("%q: %s is missing", place, slug)
			}
		}
	}
}
