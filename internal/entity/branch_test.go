package entity

import (
	"reflect"
	"testing"

	"github.com/shopspring/decimal"
)

func branchesFor(stock map[string]map[string]int) []BranchStock {
	at := func(lat, lng float64) (*float64, *float64) { return &lat, &lng }
	jkt := BranchStock{Branch: Branch{ID: "jkt", Name: "Pusat", City: "Jakarta", IsHQ: true}, Available: stock["jkt"]}
	bdg := BranchStock{Branch: Branch{ID: "bdg", Name: "Bandung"}, Available: stock["bdg"]}
	sby := BranchStock{Branch: Branch{ID: "sby", Name: "Surabaya"}, Available: stock["sby"]}
	jkt.Latitude, jkt.Longitude = at(-6.2, 106.8)
	bdg.Latitude, bdg.Longitude = at(-6.9, 107.6)
	sby.Latitude, sby.Longitude = at(-7.25, 112.75)
	return []BranchStock{jkt, bdg, sby}
}

func cartOf(qty map[string]int, ids ...string) []CartLine {
	out := make([]CartLine, len(ids))
	for i, id := range ids {
		out[i] = CartLine{Item: CartItem{VariantID: id, Quantity: qty[id]}, Variant: ProductVariant{ID: id}}
	}
	return out
}

func TestSplitCart(t *testing.T) {
	lat, lng := -6.87, 107.59 // Bandung
	for name, c := range map[string]struct {
		stock map[string]map[string]int
		near  bool
		want  map[string][]string
	}{
		"everything at the nearest": {map[string]map[string]int{"jkt": {"a": 9, "b": 9}, "bdg": {"a": 9, "b": 9}}, true, map[string][]string{"bdg": {"a", "b"}}},
		"no address: head office":   {map[string]map[string]int{"jkt": {"a": 9, "b": 9}, "bdg": {"a": 9, "b": 9}}, false, map[string][]string{"jkt": {"a", "b"}}},
		"one far parcel beats two":  {map[string]map[string]int{"sby": {"a": 9, "b": 9}, "bdg": {"a": 9}, "jkt": {"b": 9}}, true, map[string][]string{"sby": {"a", "b"}}},
		"two branches":              {map[string]map[string]int{"jkt": {"a": 9}, "bdg": {"b": 9}}, true, map[string][]string{"jkt": {"a"}, "bdg": {"b"}}},
		// Two pieces wanted: one in each branch is not enough to sell.
		"a line is never split": {map[string]map[string]int{"jkt": {"a": 1, "b": 2}, "bdg": {"a": 1}}, true, nil},
	} {
		bs := branchesFor(c.stock)
		if c.near {
			NearestFirst(bs, &lat, &lng)
		} else {
			NearestFirst(bs, nil, nil)
		}
		groups, ok, err := SplitCart(bs, cartOf(map[string]int{"a": 2, "b": 1}, "a", "b"), nil)
		if err != nil || ok != (c.want != nil) {
			t.Errorf("%s: ok = %v, %v", name, ok, err)
			continue
		}
		if !ok {
			continue
		}
		got := map[string][]string{}
		for _, g := range groups {
			for _, l := range g.Lines {
				if l.BranchID != g.Branch.ID {
					t.Errorf("%s: line of %s says %s", name, g.Branch.ID, l.BranchID)
				}
				got[g.Branch.ID] = append(got[g.Branch.ID], l.Variant.ID)
			}
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestSplitCartSkipsABranchThatCannotBring(t *testing.T) {
	bs := branchesFor(map[string]map[string]int{"jkt": {"a": 9}, "bdg": {"a": 9}})
	groups, ok, err := SplitCart(bs, cartOf(map[string]int{"a": 1}, "a"), func(b *Branch, _ []CartLine) (bool, error) { return b.ID != "jkt", nil })
	if err != nil || !ok || len(groups) != 1 || groups[0].Branch.ID != "bdg" {
		t.Fatalf("groups = %+v, %v, %v", groups, ok, err)
	}
}

func TestPricingSplitAddsUp(t *testing.T) {
	d := decimal.NewFromInt
	p := &PromotionPricing{Discount: d(10001), ShippingDiscount: d(20000), Applied: []AppliedPromotion{
		{Promotion: &Promotion{ID: "goods"}, Discount: d(10001), Items: map[string]decimal.Decimal{"a": d(3334), "b": d(6667)}},
		{Promotion: &Promotion{ID: "ship"}, Shipping: d(20000)},
	}}
	parts := p.Split([]PromotionPart{{VariantIDs: []string{"a"}, Shipping: d(18000)}, {VariantIDs: []string{"b"}, Shipping: d(9000)}, {Shipping: d(0)}})
	goods, ship := decimal.Zero, decimal.Zero
	for _, x := range parts {
		goods, ship = goods.Add(x.Discount), ship.Add(x.ShippingDiscount)
	}
	if !goods.Equal(p.Discount) || !ship.Equal(p.ShippingDiscount) {
		t.Fatalf("goods %s, shipping %s", goods, ship)
	}
	if !parts[0].Discount.Equal(d(3334)) || parts[0].ShippingDiscount.GreaterThan(d(18000)) || parts[1].ShippingDiscount.GreaterThan(d(9000)) {
		t.Errorf("parts = %+v", parts)
	}
	// Nothing to give: the promotion is not on that order at all.
	if len(parts[2].Applied) != 0 {
		t.Error("an order without a part carries the promotion")
	}
}
