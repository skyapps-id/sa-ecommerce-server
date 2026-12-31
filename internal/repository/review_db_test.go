package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	repoorder "sa-ecommerce/server/internal/repository/order"
	repoproduct "sa-ecommerce/server/internal/repository/product"
	reporeview "sa-ecommerce/server/internal/repository/review"
	"sa-ecommerce/server/internal/utils"
)

// The trigger keeps the totals right through writing, changing, hiding, showing and deleting.
func TestReviews(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	cat, product, variant := utils.NewID(), utils.NewID(), utils.NewID()
	exec(`INSERT INTO categories (id, name, slug) VALUES (?, 'Pakaian', 'pakaian')`, cat)
	exec(`INSERT INTO products (id, category_id, name, slug, status) VALUES (?, ?, 'Kaos', 'kaos', 'active')`, product, cat)
	exec(`INSERT INTO product_variants (id, product_id, sku, price, weight_gram, uom_id)
VALUES (?, ?, 'K', 50000, 200, (SELECT id FROM units_of_measure LIMIT 1))`, variant, product)

	orders, repo, products := repoorder.NewRepository(db), reporeview.NewRepository(db), repoproduct.NewRepository(db)
	order := func(no, name string) *entity.Order {
		t.Helper()
		price := decimal.NewFromInt(50000)
		c := &entity.Checkout{IdempotencyKey: no, Total: price, ExpiresAt: time.Now()}
		o := &entity.Order{BranchID: hq(t, db), OrderNo: no, ContactName: name, Status: entity.OrderCompleted, Subtotal: price,
			Total: price, ExpiresAt: time.Now(), Items: []entity.OrderItem{{ProductID: product, VariantID: variant,
				ProductName: "Kaos", ProductSlug: "kaos", SKU: "K", Price: price, Quantity: 1, LineTotal: price}}}
		if err := db.Transaction(func(tx *gorm.DB) error { return createOrder(ctx, orders, tx, c, o) }); err != nil {
			t.Fatal(err)
		}
		return o
	}
	save := func(o *entity.Order, rating int, comment string) entity.ProductReview {
		t.Helper()
		item := o.Items[0].ID
		if err := repo.Save(ctx, &entity.ProductReview{OrderItemID: item, ProductID: product, Rating: rating, Comment: comment}); err != nil {
			t.Fatal(err)
		}
		m, err := repo.ByOrders(ctx, []string{o.ID})
		if err != nil {
			t.Fatal(err)
		}
		return m[item]
	}
	stars := func(want [5]int) {
		t.Helper()
		p, err := products.FindBySlug(ctx, "kaos")
		if err != nil {
			t.Fatal(err)
		}
		list, err := products.FindAll(ctx, entity.ProductFilter{PublicOnly: true, Page: 1, Limit: 5})
		if err != nil || len(list.Items) != 1 {
			t.Fatal(list, err)
		}
		for _, r := range []*entity.RatingSummary{p.Rating, list.Items[0].Rating} {
			if want == [5]int{} {
				if r != nil {
					t.Fatalf("rating = %v, want none", r)
				}
			} else if r == nil || r.Stars != want {
				t.Fatalf("rating = %v, want %v", r, want)
			}
		}
	}

	stars([5]int{})
	first, second := order("SA-1", "Siti Rahma"), order("SA-2", "Budi")
	a := save(first, 5, "Bagus 100%")
	if a.AuthorName != "Siti Rahma" || a.OrderNo != "SA-1" || a.ProductName != "Kaos" {
		t.Fatalf("review = %+v", a)
	}
	b := save(second, 2, "Kekecilan")
	stars([5]int{0, 1, 0, 0, 1})
	if again := save(second, 4, "Ternyata pas"); again.ID != b.ID || again.Rating != 4 || !again.CreatedAt.Equal(b.CreatedAt) {
		t.Fatalf("changed = %+v", again)
	}
	stars([5]int{0, 0, 0, 1, 1})

	ids := func(f entity.ReviewFilter, limit int, wantMore bool) string {
		t.Helper()
		f.Page, f.Limit = 1, limit
		rows, more, err := repo.List(ctx, f)
		if err != nil || more != wantMore {
			t.Fatal(rows, more, err)
		}
		out := ""
		for _, r := range rows {
			out += r.OrderNo + " "
		}
		return out
	}
	for name, c := range map[string]struct {
		f    entity.ReviewFilter
		want string
	}{
		"newest":  {entity.ReviewFilter{ProductID: product}, "SA-2 SA-1 "},
		"highest": {entity.ReviewFilter{Sort: entity.ReviewHighest}, "SA-1 SA-2 "},
		"lowest":  {entity.ReviewFilter{Sort: entity.ReviewLowest}, "SA-2 SA-1 "},
		"stars":   {entity.ReviewFilter{Ratings: []int{5, 1}}, "SA-1 "},
		"percent": {entity.ReviewFilter{Query: "%"}, "SA-1 "},
		"author":  {entity.ReviewFilter{Query: "budi"}, "SA-2 "},
	} {
		if got := ids(c.f, 5, false); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if got := ids(entity.ReviewFilter{}, 1, true); got != "SA-2 " {
		t.Errorf("first page: %q", got)
	}

	if err := repo.SetHidden(ctx, a.ID, true); err != nil {
		t.Fatal(err)
	}
	stars([5]int{0, 0, 0, 1, 0})
	save(first, 1, "Diubah saat disembunyikan")
	stars([5]int{0, 0, 0, 1, 0})
	if got := ids(entity.ReviewFilter{Statuses: []entity.ReviewStatus{entity.ReviewHidden}}, 5, false); got != "SA-1 " {
		t.Errorf("hidden: %q", got)
	}
	if err := repo.SetHidden(ctx, a.ID, false); err != nil {
		t.Fatal(err)
	}
	stars([5]int{1, 0, 0, 1, 0})

	if err := repo.SetReply(ctx, a.ID, "Terima kasih", time.Now()); err != nil {
		t.Fatal(err)
	}
	if r, err := repo.FindByID(ctx, a.ID); err != nil || r.Reply != "Terima kasih" || r.RepliedAt == nil {
		t.Fatal(r, err)
	}
	if err := repo.SetReply(ctx, a.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if r, err := repo.FindByID(ctx, a.ID); err != nil || r.Reply != "" || r.RepliedAt != nil {
		t.Fatal(r, err)
	}
	exec(`DELETE FROM product_reviews`)
	stars([5]int{})
}
