package marketplace

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/marketplace"
)

func TestToProduct(t *testing.T) {
	long := strings.Repeat("x", 60)
	p := toProduct(&marketplace.Item{ID: "9", Name: strings.Repeat("é", 200), Tiers: []string{"Warna", "warna"}, Models: []marketplace.ItemModel{
		{SKU: " A/1 b ", Options: []string{long + "1", "S"}, WeightGram: 5},
		{SKU: "a-1-b", Options: []string{long + "2", "S"}},
		{Options: []string{long + "1", ""}},
	}}, "c")
	if len([]rune(p.Name)) != maxName || p.OptionNames[1] != "warna-2" || p.Status != entity.ProductDraft {
		t.Fatalf("%+v", p)
	}
	for i, want := range []string{"A-1-b", "a-1-b-2", "SHP-9-3"} {
		if p.Variants[i].SKU != want {
			t.Errorf("%q, want %q", p.Variants[i].SKU, want)
		}
	}
	a, b, c := p.Variants[0], p.Variants[1], p.Variants[2]
	if a.Options["Warna"] == b.Options["Warna"] || a.Options["Warna"] != c.Options["Warna"] || len(b.Options["Warna"]) > maxOption || c.Options["warna-2"] == "" {
		t.Errorf("%v %v %v", a.Options, b.Options, c.Options)
	}
	if a.WeightGram != 5 || b.WeightGram != defaultWeight {
		t.Error(a.WeightGram, b.WeightGram)
	}
}

func TestShopPrice(t *testing.T) {
	for _, x := range []struct {
		price  string
		markup int
		want   int64
	}{{"10000", 0, 10000}, {"10050", 0, 10050}, {"10000", 10, 11000}, {"10010", 10, 11100}} {
		if got := shopPrice(decimal.RequireFromString(x.price), x.markup); got != x.want {
			t.Errorf("%+v: %d", x, got)
		}
	}
}

func TestCheckChoices(t *testing.T) {
	asked := []entity.MarketplaceAttribute{{ID: "1", Required: true, Max: 1, Values: []entity.MarketplaceAttributeValue{{ID: "11", Name: "Campuran",
		Children: []entity.MarketplaceAttribute{{ID: "2", Required: true, Free: true, Max: 1, Units: []string{"g"}}}}}}}
	type in = map[string][]entity.MarketplaceChosenValue
	out, err := checkChoices(asked, in{"1": {{ID: "11"}}, "2": {{Name: "5", Unit: "g"}}, "99": {{ID: "1"}}})
	if err != nil || len(out) != 2 || out[0].Values[0].Name != "Campuran" || out[1].Values[0].ID != "0" {
		t.Fatal(out, err)
	}
	for name, x := range map[string]in{"nothing": {}, "unknown": {"1": {{ID: "12"}}}, "typed": {"1": {{Name: "x"}}}, "no child": {"1": {{ID: "11"}}},
		"no unit": {"1": {{ID: "11"}}, "2": {{Name: "5"}}}, "two": {"1": {{ID: "11"}, {ID: "11"}}}} {
		if _, err := checkChoices(asked, x); err == nil {
			t.Error(name, " passed")
		}
	}
}

func TestCategories(t *testing.T) {
	list := leaves([]marketplace.Category{{ID: "1", ParentID: "0", Name: "Fashion"}, {ID: "2", ParentID: "1", Name: "Kaos", Leaf: true}})
	if len(list) != 1 || list[0].Path != "Fashion › Kaos" {
		t.Fatal(list)
	}
	if got := search(list, "KAOS fash", func(x entity.MarketplaceCategory) string { return x.Path }, 5); len(got) != 1 {
		t.Fatal(got)
	}
}
