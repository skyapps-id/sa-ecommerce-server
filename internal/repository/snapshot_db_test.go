package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	repoorder "sa-ecommerce/server/internal/repository/order"
	"sa-ecommerce/server/internal/utils"
)

// A snapshot keeps the product as ordered, and orders of an unchanged product share it.
func TestProductSnapshots(t *testing.T) {
	db := testDB(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	cat, product, variant := utils.NewID(), utils.NewID(), utils.NewID()
	exec(`INSERT INTO categories (id, name, slug) VALUES (?, 'Pakaian', 'pakaian')`, cat)
	exec(`INSERT INTO products (id, category_id, name, slug, description, status, option_names, translations)
VALUES (?, ?, 'Kaos', 'kaos', 'Katun', 'active', '["Ukuran"]', '{"en":{"name":"Tee","slug":"tee","option_names":["Size"]}}')`, product, cat)
	exec(`INSERT INTO product_variants (id, product_id, sku, options, price, weight_gram, uom_id)
VALUES (?, ?, 'K-M', '{"Ukuran":"M"}', 50000, 200, (SELECT id FROM units_of_measure LIMIT 1))`, variant, product)
	exec(`INSERT INTO product_images (id, product_id, url, sort_order) VALUES (?, ?, '/b.webp', 1), (?, ?, '/a.webp', 0)`,
		utils.NewID(), product, utils.NewID(), product)

	repo := repoorder.NewRepository(db)
	compare := decimal.NewFromInt(60000)
	order := func(no string) string {
		t.Helper()
		price := decimal.NewFromInt(50000)
		c := &entity.Checkout{IdempotencyKey: no, Total: price, ExpiresAt: time.Now()}
		o := &entity.Order{BranchID: hq(t, db), OrderNo: no, Status: entity.OrderPendingPayment, Subtotal: price, Total: price,
			ExpiresAt: time.Now(), Items: []entity.OrderItem{{ProductID: product, VariantID: variant, ProductName: "Kaos",
				ProductSlug: "kaos", SKU: "K-M", Price: price, Quantity: 1, LineTotal: price,
				Options: map[string]string{"Ukuran": "M"}, CompareAtPrice: &compare}}}
		if err := db.Transaction(func(tx *gorm.DB) error { return createOrder(context.Background(), repo, tx, c, o) }); err != nil {
			t.Fatal(err)
		}
		return o.Items[0].ID
	}
	count := func(want int) {
		t.Helper()
		var n int
		if err := db.Raw(`SELECT count(*) FROM product_snapshots`).Scan(&n).Error; err != nil || n != want {
			t.Fatalf("snapshots = %d, want %d (%v)", n, want, err)
		}
	}

	first := order("SA-1")
	order("SA-2")
	count(1)
	exec(`UPDATE products SET name = 'Kaos Baru', description = 'Poliester' WHERE id = ?`, product)
	exec(`DELETE FROM product_images`)
	exec(`INSERT INTO product_specs (product_id, sort_order, name, value, translations, is_highlight) VALUES
(?, 1, 'Berat', '200 g', '{}', false), (?, 0, 'Bahan', 'Katun', '{"en":{"name":"Material","value":"Cotton"}}', true)`, product, product)
	third := order("SA-3")
	count(2)

	s, err := repo.ItemSnapshot(context.Background(), first)
	if err != nil {
		t.Fatal(err)
	}
	p := s.Product
	if p.Name != "Kaos" || p.Description != "Katun" || p.Category.Name != "Pakaian" || !s.CompareAtPrice.Equal(compare) {
		t.Fatalf("snapshot = %+v", s)
	}
	if len(p.Images) != 2 || p.Images[0].URL != "/a.webp" {
		t.Fatalf("images = %+v", p.Images)
	}
	if en := p.Localized("en"); en.Name != "Tee" || en.Variants[0].Options["Size"] != "M" {
		t.Fatalf("english = %+v", en)
	}
	if len(p.Specs) != 0 {
		t.Fatalf("specs from before they were added = %+v", p.Specs)
	}
	s, err = repo.ItemSnapshot(context.Background(), third)
	if err != nil {
		t.Fatal(err)
	}
	if en := s.Product.Localized("en").Specs; len(en) != 2 || en[0].Name != "Material" || en[0].Value != "Cotton" || en[1].Name != "Berat" || !en[0].IsHighlight || en[1].IsHighlight {
		t.Fatalf("specs = %+v", en)
	}
	if _, err := repo.ItemSnapshot(context.Background(), utils.NewID()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("unknown item: %v", err)
	}
}

// hq is the head office every database starts with.
func hq(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var id string
	if err := db.Raw("SELECT id FROM branches WHERE is_hq").Scan(&id).Error; err != nil || id == "" {
		t.Fatalf("no head office: %v", err)
	}
	return id
}

// createOrder stores an order as the only one of its checkout.
func createOrder(ctx context.Context, repo *repoorder.Repository, tx *gorm.DB, c *entity.Checkout, o *entity.Order) error {
	if err := repo.CreateCheckout(ctx, tx, c); err != nil {
		return err
	}
	o.CheckoutID = c.ID
	return repo.Create(ctx, tx, o)
}
