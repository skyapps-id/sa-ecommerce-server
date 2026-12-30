package repository_test

import (
	"context"
	"testing"

	repoproduct "sa-ecommerce/server/internal/repository/product"
	"sa-ecommerce/server/internal/utils"
)

func TestFindRelated(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	category := func(slug string, parent any, active bool) string {
		id := utils.NewID()
		exec(`INSERT INTO categories (id, name, slug, parent_id, is_active) VALUES (?, ?, ?, ?, ?)`, id, slug, slug, parent, active)
		return id
	}
	names := map[string]string{}
	product := func(slug, category, status string, withVariant bool) string {
		id := utils.NewID()
		names[id] = slug
		// All of the same age: the id decides which side of the opened one they are on.
		exec(`INSERT INTO products (id, category_id, name, slug, status, created_at) VALUES (?, ?, ?, ?, ?, '2026-01-01')`, id, category, slug, slug, status)
		if withVariant {
			exec(`INSERT INTO product_variants (id, product_id, sku, price, weight_gram, uom_id)
VALUES (?, ?, ?, 50000, 200, (SELECT id FROM units_of_measure LIMIT 1))`, utils.NewID(), id, slug)
		}
		return id
	}
	fashion := category("fashion", nil, true)
	shirts, shoes := category("shirts", fashion, true), category("shoes", fashion, true)
	closed, kitchen := category("closed", fashion, false), category("kitchen", nil, true)

	product("older", shirts, "active", true)
	opened := product("opened", shirts, "active", true)
	product("newer", shirts, "active", true)
	product("shoe", shoes, "active", true)
	product("parent", fashion, "active", true)
	product("pan", kitchen, "active", true)
	product("draft", shirts, "draft", true)
	product("empty", shirts, "active", false)
	product("hidden", closed, "active", true)

	repo := repoproduct.NewRepository(db)
	found, err := repo.FindRelated(ctx, opened)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, p := range found {
		got[names[p.ID]] = p.Distance
	}
	want := map[string]int{"older": 0, "newer": 0, "shoe": 1, "parent": 1, "pan": 2}
	if len(got) != len(want) || len(found) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for slug, distance := range want {
		if d, ok := got[slug]; !ok || d != distance {
			t.Errorf("%s: distance %d (found %v), want %d", slug, d, ok, distance)
		}
	}
	if found, err := repo.FindRelated(ctx, utils.NewID()); err != nil || len(found) != 0 {
		t.Errorf("unknown product: %v, %v", found, err)
	}
}
