package product

import (
	"strings"
	"testing"

	"sa-ecommerce/server/internal/entity"
)

func TestPickRelated(t *testing.T) {
	item := func(id string, distance int, price int64, stock int) entity.RelatedProduct {
		return entity.RelatedProduct{ProductSummary: entity.ProductSummary{ID: id, PriceMin: rp(price), Available: stock}, Distance: distance}
	}
	pick := func(found ...entity.RelatedProduct) string {
		var ids []string
		for _, p := range pickRelated(100_000, found) {
			ids = append(ids, p.ID)
		}
		return strings.Join(ids, " ")
	}

	// Sold out last, then the category, then the price ratio; others fill one row only.
	got := pick(
		item("gone", 0, 100_000, 0), item("other1", 2, 90_000, 5), item("sibling", 1, 100_000, 1),
		item("half", 0, 50_000, 1), item("plus", 0, 170_000, 1), item("other2", 2, 10_000, 5),
	)
	if got != "plus half sibling other1 gone" {
		t.Errorf("got %q", got)
	}

	var many []entity.RelatedProduct
	for range 12 {
		many = append(many, item("x", 0, 1000, 1))
	}
	if n := len(strings.Fields(pick(append(many, item("other", 2, 100_000, 1))...))); n != relatedMax {
		t.Errorf("%d products, want %d", n, relatedMax)
	}
	if got := pick(); got != "" {
		t.Errorf("got %q for an empty store", got)
	}
}
