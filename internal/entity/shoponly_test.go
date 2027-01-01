package entity

import "testing"

// A product sold only in other shops can't be bought here, whatever the stock.
func TestShopOnlyIsNotBuyable(t *testing.T) {
	l := CartLine{
		Item:           CartItem{Quantity: 1},
		Variant:        ProductVariant{IsActive: true, StockOnHand: 5},
		Product:        Product{Status: ProductActive},
		CategoryActive: true,
	}
	if l.Problem() != CartProblemNone {
		t.Fatalf("on the website: problem %q", l.Problem())
	}
	l.Product.ShopOnly = true
	if l.Problem() != CartProblemUnavailable || l.MaxQuantity() != 0 {
		t.Fatalf("shop only: problem %q, max %d", l.Problem(), l.MaxQuantity())
	}
	it := FlashSaleItem{Variant: l.Variant, Product: l.Product, CategoryActive: true}
	if it.Buyable() {
		t.Fatal("shop only: flash item still for sale")
	}
}
