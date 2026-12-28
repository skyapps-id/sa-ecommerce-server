package entity

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestFlashSaleStatus(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	s := FlashSale{StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour), IsActive: true}
	cases := []struct {
		at   time.Time
		want FlashSaleStatus
	}{
		{now.Add(-2 * time.Hour), FlashSaleScheduled},
		{now.Add(-time.Hour), FlashSaleLive},
		{now, FlashSaleLive},
		{now.Add(time.Hour), FlashSaleEnded},
	}
	for _, c := range cases {
		if got := s.Status(c.at); got != c.want {
			t.Errorf("Status(%s) = %s, want %s", c.at, got, c.want)
		}
	}
	s.IsActive = false
	if s.Status(now) != FlashSaleInactive {
		t.Error("inactive session reported as running")
	}
	other := FlashSale{StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour)}
	if s.Overlaps(other) {
		t.Error("back-to-back sessions overlap")
	}
	other.StartsAt = now.Add(59 * time.Minute)
	if !s.Overlaps(other) {
		t.Error("overlap not found")
	}
}

func TestFlashOfferAllowance(t *testing.T) {
	two := 2
	cases := []struct {
		name  string
		offer FlashOffer
		want  int
	}{
		{"quota only", FlashOffer{Quota: 10, Sold: 7}, 3},
		{"limit tighter", FlashOffer{Quota: 10, Sold: 0, PerCustomerLimit: &two}, 2},
		{"limit partly used", FlashOffer{Quota: 10, Sold: 1, PerCustomerLimit: &two, Bought: 1}, 1},
		{"limit used up", FlashOffer{Quota: 10, Sold: 2, PerCustomerLimit: &two, Bought: 2}, 0},
		{"sold out", FlashOffer{Quota: 5, Sold: 5}, 0},
	}
	for _, c := range cases {
		if got := c.offer.Allowance(); got != c.want {
			t.Errorf("%s: allowance %d, want %d", c.name, got, c.want)
		}
	}
	if p := (FlashOffer{Quota: 3, Sold: 2}).SoldPercent(); p != 66 {
		t.Errorf("sold percent = %d", p)
	}
}

func TestCartLineFlashPricing(t *testing.T) {
	two := 2
	compare := decimal.NewFromInt(90000)
	line := CartLine{
		Item: CartItem{Quantity: 2},
		Variant: ProductVariant{Price: decimal.NewFromInt(75000), CompareAtPrice: &compare, StockOnHand: 10, IsActive: true,
			Flash: &FlashOffer{Price: decimal.NewFromInt(50000), Quota: 10, PerCustomerLimit: &two}},
		Product:        Product{Status: ProductActive},
		CategoryActive: true,
	}
	if line.UnitPrice().IntPart() != 50000 || line.Total().IntPart() != 100000 || line.CompareAt().IntPart() != 90000 {
		t.Fatalf("unit %s, total %s, compare %s", line.UnitPrice(), line.Total(), line.CompareAt())
	}
	if line.Problem() != CartProblemNone || line.MaxQuantity() != 2 {
		t.Fatalf("problem %q, max %d", line.Problem(), line.MaxQuantity())
	}
	line.Item.Quantity = 3
	if line.Problem() != CartProblemFlashLimit {
		t.Fatalf("problem = %q, want flash_limit", line.Problem())
	}
	// Limit used up by earlier orders: back to the normal price, no problem.
	line.Variant.Flash.Bought = 2
	if line.UnitPrice().IntPart() != 75000 || line.Problem() != CartProblemNone || line.MaxQuantity() != 10 {
		t.Fatalf("used up: unit %s, problem %q, max %d", line.UnitPrice(), line.Problem(), line.MaxQuantity())
	}
	// No compare-at price: the normal price is struck through.
	line.Variant.Flash.Bought = 0
	line.Variant.CompareAtPrice = nil
	if line.CompareAt().IntPart() != 75000 {
		t.Fatalf("compare = %s", line.CompareAt())
	}
}
