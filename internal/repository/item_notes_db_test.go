package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	repocart "sa-ecommerce/server/internal/repository/cart"
	repoorder "sa-ecommerce/server/internal/repository/order"
	"sa-ecommerce/server/internal/utils"
)

func TestItemNotes(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	cat, product := utils.NewID(), utils.NewID()
	variants := []string{utils.NewID(), utils.NewID()}
	exec(`INSERT INTO categories (id, name, slug) VALUES (?, 'Pakaian', 'pakaian')`, cat)
	exec(`INSERT INTO products (id, category_id, name, slug, status, option_names) VALUES (?, ?, 'Kaos', 'kaos', 'active', '["Ukuran"]')`, product, cat)
	exec(`INSERT INTO product_variants (id, product_id, sku, options, price, weight_gram, uom_id)
VALUES (?, ?, 'K-M', '{"Ukuran":"M"}', 50000, 200, (SELECT id FROM units_of_measure LIMIT 1)),
(?, ?, 'K-L', '{"Ukuran":"L"}', 50000, 200, (SELECT id FROM units_of_measure LIMIT 1))`, variants[0], product, variants[1], product)

	carts := repocart.NewRepository(db)
	hash, expires := "hash", time.Now().Add(time.Hour)
	c := &entity.Cart{TokenHash: &hash, ExpiresAt: &expires}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	notes := func() map[string]string {
		t.Helper()
		lines, err := carts.Lines(ctx, nil, c.ID)
		must(err)
		out := map[string]string{}
		for _, l := range lines {
			out[l.Item.VariantID] = l.Item.Note
		}
		return out
	}
	must(carts.CreateGuest(ctx, nil, c))
	for _, v := range variants {
		must(carts.SetQuantity(ctx, nil, c.ID, v, 1))
	}
	must(carts.SetNote(ctx, nil, c.ID, variants[0], "lama"))
	must(carts.SetNote(ctx, nil, c.ID, variants[0], "Warna hitam"))
	must(carts.SetQuantity(ctx, nil, c.ID, variants[0], 3))
	if n := notes(); n[variants[0]] != "Warna hitam" || n[variants[1]] != "" {
		t.Fatalf("cart notes = %v", n)
	}
	must(carts.SetNote(ctx, nil, c.ID, variants[0], ""))
	if n := notes(); n[variants[0]] != "" {
		t.Fatalf("removed note = %v", n)
	}

	price := decimal.NewFromInt(50000)
	item := func(v, note string) entity.OrderItem {
		return entity.OrderItem{ProductID: product, VariantID: v, ProductName: "Kaos", ProductSlug: "kaos", SKU: v,
			Price: price, Quantity: 1, LineTotal: price, Note: note}
	}
	orders := repoorder.NewRepository(db)
	must(orders.Create(ctx, nil, &entity.Order{OrderNo: "SA-1", Status: entity.OrderPendingPayment, IdempotencyKey: "k",
		Subtotal: price, Total: price, ExpiresAt: expires,
		Items: []entity.OrderItem{item(variants[0], "Warna hitam"), item(variants[1], "")}}))
	o, err := orders.FindByNo(ctx, nil, "SA-1")
	must(err)
	if len(o.Items) != 2 || o.Items[0].Note != "Warna hitam" || o.Items[1].Note != "" {
		t.Fatalf("order items = %+v", o.Items)
	}
}
