package entity

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

var promoNow = time.Date(2026, 12, 30, 5, 0, 0, 0, time.UTC)

func idr(n int64) decimal.Decimal { return decimal.NewFromInt(n) }

func fee(n int64) *decimal.Decimal { d := idr(n); return &d }

// promo is a live promotion for everyone on everything.
func promo(id string, reward PromotionReward, change func(*Promotion)) Promotion {
	p := Promotion{ID: id, Name: id, Kind: PromotionAuto, Status: PromotionActive, StartsAt: promoNow.Add(-time.Hour),
		Audience: AudienceEveryone, Scope: PromotionScopeAll, Reward: reward}
	if change != nil {
		change(&p)
	}
	return p
}

func line(product string, qty int, price int64) PromotionLine {
	return PromotionLine{VariantID: product + "-v", ProductID: product, CategoryIDs: []string{"kids", "fashion"}, Quantity: qty, UnitPrice: idr(price)}
}

func voucher(code string, p Promotion) PromotionVoucherInput {
	p.Kind = PromotionVoucher
	return PromotionVoucherInput{Code: code, Promotion: &p, Voucher: &PromotionCode{ID: code, Code: code, IsActive: true}}
}

func wantPrice(t *testing.T, p PromotionPricing, discount, shipping int64) {
	t.Helper()
	if !p.Discount.Equal(idr(discount)) || !p.ShippingDiscount.Equal(idr(shipping)) {
		t.Fatalf("discount %s shipping %s, want %d and %d (applied %d, rejected %+v)",
			p.Discount, p.ShippingDiscount, discount, shipping, len(p.Applied), p.Rejected)
	}
	sum := decimal.Zero
	for _, a := range p.Applied {
		items := decimal.Zero
		for _, v := range a.Items {
			items = items.Add(v)
		}
		if !items.Equal(a.Discount) {
			t.Fatalf("%s: items add up to %s, discount %s", a.Promotion.ID, items, a.Discount)
		}
		sum = sum.Add(a.Discount)
	}
	if !sum.Equal(p.Discount) {
		t.Fatalf("applied add up to %s, discount %s", sum, p.Discount)
	}
}

func wantReason(t *testing.T, p PromotionPricing, code string, want PromotionReason) {
	t.Helper()
	for _, r := range p.Rejected {
		if r.Code == code {
			if r.Reason != want {
				t.Fatalf("%s: %s, want %s", code, r.Reason, want)
			}
			return
		}
	}
	t.Fatalf("%s was not rejected", code)
}

func TestPromotionRewards(t *testing.T) {
	percent := func(n int64, cap *decimal.Decimal) Promotion {
		return promo("percent", RewardPercentage, func(p *Promotion) { p.Percent, p.MaxDiscount = idr(n), cap })
	}
	for name, tc := range map[string]struct {
		p                  Promotion
		lines              []PromotionLine
		shipping           *decimal.Decimal
		discount, delivery int64
	}{
		"percentage":              {percent(10, nil), []PromotionLine{line("a", 2, 75000)}, nil, 15000, 0},
		"percentage rounds down":  {percent(10, nil), []PromotionLine{line("a", 1, 33333)}, nil, 3333, 0},
		"percentage cap is whole": {percent(50, fee(20000)), []PromotionLine{line("a", 1, 60000), line("b", 1, 30000)}, nil, 20000, 0},
		"fixed": {promo("f", RewardFixedAmount, func(p *Promotion) { p.Amount = idr(50000) }),
			[]PromotionLine{line("a", 1, 100000), line("b", 1, 100000), line("c", 1, 100000)}, nil, 50000, 0},
		"fixed never below zero": {promo("f", RewardFixedAmount, func(p *Promotion) { p.Amount = idr(50000) }),
			[]PromotionLine{line("a", 1, 30000)}, nil, 30000, 0},
		"buy 2 get 1": {promo("b", RewardBuyXGetY, func(p *Promotion) { p.BuyQuantity, p.GetQuantity = 2, 1 }),
			[]PromotionLine{line("a", 6, 10000)}, nil, 20000, 0},
		"free shipping":        {promo("s", RewardFreeShipping, nil), []PromotionLine{line("a", 1, 10000)}, fee(18000), 0, 18000},
		"free shipping capped": {promo("s", RewardFreeShipping, func(p *Promotion) { p.MaxDiscount = fee(10000) }), []PromotionLine{line("a", 1, 10000)}, fee(18000), 0, 10000},
		"no delivery yet":      {promo("s", RewardFreeShipping, nil), []PromotionLine{line("a", 1, 10000)}, nil, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			c := PromotionCart{Now: promoNow, Lines: tc.lines, Autos: []Promotion{tc.p}}
			wantPrice(t, c.Price(tc.shipping), tc.discount, tc.delivery)
		})
	}
}

func TestBuyXGetYFreesTheCheapestVariant(t *testing.T) {
	small, big := line("a", 2, 80000), line("a", 1, 100000)
	small.VariantID, big.VariantID = "small", "big"
	c := PromotionCart{Now: promoNow, Lines: []PromotionLine{big, small},
		Autos: []Promotion{promo("b", RewardBuyXGetY, func(p *Promotion) { p.BuyQuantity, p.GetQuantity = 2, 1 })}}
	got := c.Price(nil)
	wantPrice(t, got, 80000, 0)
	if !got.Applied[0].Items["small"].Equal(idr(80000)) {
		t.Fatalf("items = %v", got.Applied[0].Items)
	}
	// Two different products do not make a set.
	c.Lines = []PromotionLine{line("a", 2, 80000), line("b", 1, 10000)}
	wantPrice(t, c.Price(nil), 0, 0)
	if chk := c.Check(&c.Autos[0]); chk.Reason != ReasonMinQuantity || chk.MissingQuantity != 1 {
		t.Fatalf("check = %+v", chk)
	}
}

func TestPromotionScope(t *testing.T) {
	flash := line("f", 1, 500000)
	flash.IsFlash = true
	toy := line("toy", 1, 40000)
	toy.CategoryIDs = []string{"toys"}
	lines := []PromotionLine{flash, line("a", 1, 100000), toy}
	ten := func(change func(*Promotion)) Promotion {
		return promo("p", RewardPercentage, func(p *Promotion) { p.Percent = idr(10); change(p) })
	}
	for name, tc := range map[string]struct {
		p      Promotion
		want   int64
		reason PromotionReason
	}{
		"flash sale items are left out": {ten(func(*Promotion) {}), 14000, ""},
		"a parent category":             {ten(func(p *Promotion) { p.Scope, p.CategoryIDs = PromotionScopeCategories, []string{"fashion"} }), 10000, ""},
		"products":                      {ten(func(p *Promotion) { p.Scope, p.ProductIDs = PromotionScopeProducts, []string{"toy"} }), 4000, ""},
		"exclusion":                     {ten(func(p *Promotion) { p.ExcludedIDs = []string{"a"} }), 4000, ""},
		"nothing matches":               {ten(func(p *Promotion) { p.Scope, p.ProductIDs = PromotionScopeProducts, []string{"x"} }), 0, ReasonNoItems},
		"only items in scope reach the minimum": {ten(func(p *Promotion) {
			p.Scope, p.ProductIDs, p.MinSpend = PromotionScopeProducts, []string{"toy"}, idr(100000)
		}), 0, ReasonMinSpend},
	} {
		t.Run(name, func(t *testing.T) {
			c := PromotionCart{Now: promoNow, Lines: lines, Autos: []Promotion{tc.p}}
			wantPrice(t, c.Price(nil), tc.want, 0)
			if got := c.Check(&tc.p); got.Reason != tc.reason {
				t.Fatalf("reason = %q, want %q", got.Reason, tc.reason)
			}
		})
	}
}

func TestPromotionShopper(t *testing.T) {
	one := 1
	for name, tc := range map[string]struct {
		change  func(*Promotion)
		shopper *PromotionShopper
		want    PromotionReason
	}{
		"guest, for everyone":   {func(*Promotion) {}, nil, ""},
		"guest, members only":   {func(p *Promotion) { p.Audience = AudienceMembers }, nil, ReasonLoginRequired},
		"guest, per customer":   {func(p *Promotion) { p.PerCustomerLimit = &one }, nil, ReasonLoginRequired},
		"first order":           {func(p *Promotion) { p.Audience = AudienceNewCustomers }, &PromotionShopper{ID: "c", IsNew: true}, ""},
		"not the first order":   {func(p *Promotion) { p.Audience = AudienceNewCustomers }, &PromotionShopper{ID: "c"}, ReasonNotForYou},
		"tier":                  {func(p *Promotion) { p.Audience, p.TierIDs = AudienceTiers, []string{"gold"} }, &PromotionShopper{ID: "c", TierID: "gold"}, ""},
		"other tier":            {func(p *Promotion) { p.Audience, p.TierIDs = AudienceTiers, []string{"gold"} }, &PromotionShopper{ID: "c", TierID: "silver"}, ReasonNotForYou},
		"chosen customer":       {func(p *Promotion) { p.Audience, p.CustomerIDs = AudienceCustomers, []string{"c"} }, &PromotionShopper{ID: "c"}, ""},
		"another customer":      {func(p *Promotion) { p.Audience, p.CustomerIDs = AudienceCustomers, []string{"d"} }, &PromotionShopper{ID: "c"}, ReasonNotForYou},
		"used by this customer": {func(p *Promotion) { p.PerCustomerLimit = &one }, &PromotionShopper{ID: "c", Used: map[string]int{"p": 1}}, ReasonCustomerLimit},
		"used up":               {func(p *Promotion) { p.UsageLimit, p.Used = &one, 1 }, nil, ReasonUsedUp},
		"not started":           {func(p *Promotion) { p.StartsAt = promoNow.Add(time.Hour) }, nil, ReasonNotStarted},
		"over":                  {func(p *Promotion) { p.EndsAt = &promoNow }, nil, ReasonEnded},
		"paused":                {func(p *Promotion) { p.Status = PromotionPaused }, nil, ReasonEnded},
	} {
		t.Run(name, func(t *testing.T) {
			p := promo("p", RewardFixedAmount, func(p *Promotion) { p.Amount = idr(1000); tc.change(p) })
			c := PromotionCart{Now: promoNow, Shopper: tc.shopper, Lines: []PromotionLine{line("a", 1, 50000)}}
			if got := c.Check(&p); got.Reason != tc.want {
				t.Fatalf("reason = %q, want %q", got.Reason, tc.want)
			}
		})
	}
}

func TestPromotionCombinations(t *testing.T) {
	pct := func(id string, n int64, combine bool) Promotion {
		return promo(id, RewardPercentage, func(p *Promotion) { p.Percent, p.IsCombinable = idr(n), combine })
	}
	off := func(id string, n int64, combine bool) Promotion {
		return promo(id, RewardFixedAmount, func(p *Promotion) { p.Amount, p.IsCombinable = idr(n), combine })
	}
	ship := promo("ship", RewardFreeShipping, func(p *Promotion) { p.IsCombinable = true })
	lines := []PromotionLine{line("a", 1, 100000)}

	t.Run("combinable ones stack, one percentage per line", func(t *testing.T) {
		c := PromotionCart{Now: promoNow, Lines: lines, Autos: []Promotion{pct("p10", 10, true), pct("p20", 20, true), off("f", 5000, true), ship}}
		got := c.Price(fee(9000))
		wantPrice(t, got, 25000, 9000)
		if len(got.Applied) != 3 {
			t.Fatalf("applied %d, want 3: the smaller percentage gives nothing", len(got.Applied))
		}
	})
	t.Run("a bigger exclusive one wins alone", func(t *testing.T) {
		c := PromotionCart{Now: promoNow, Lines: lines, Autos: []Promotion{pct("p10", 10, true), off("big", 40000, false)}}
		wantPrice(t, c.Price(nil), 40000, 0)
	})
	t.Run("a voucher joins combinable promotions", func(t *testing.T) {
		c := PromotionCart{Now: promoNow, Lines: lines, Autos: []Promotion{pct("p10", 10, true)},
			Vouchers: []PromotionVoucherInput{voucher("HEMAT", off("v", 7000, true))}}
		wantPrice(t, c.Price(nil), 17000, 0)
	})
	t.Run("a voucher never makes the order dearer", func(t *testing.T) {
		c := PromotionCart{Now: promoNow, Lines: lines, Autos: []Promotion{off("auto", 20000, false)},
			Vouchers: []PromotionVoucherInput{voucher("KECIL", off("v", 5000, false))}}
		got := c.Price(nil)
		wantPrice(t, got, 20000, 0)
		wantReason(t, got, "KECIL", ReasonBetterPromo)
	})
	t.Run("on equal value the voucher wins", func(t *testing.T) {
		c := PromotionCart{Now: promoNow, Lines: lines, Autos: []Promotion{off("auto", 5000, false)},
			Vouchers: []PromotionVoucherInput{voucher("SAMA", off("v", 5000, false))}}
		got := c.Price(nil)
		wantPrice(t, got, 5000, 0)
		if len(got.Rejected) != 0 || got.Applied[0].Voucher == nil {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("one goods voucher and one shipping voucher", func(t *testing.T) {
		c := PromotionCart{Now: promoNow, Lines: lines, Vouchers: []PromotionVoucherInput{
			voucher("A", off("a", 5000, true)), voucher("B", off("b", 6000, true)), voucher("ONGKIR", ship)}}
		got := c.Price(fee(9000))
		wantPrice(t, got, 5000, 9000)
		wantReason(t, got, "B", ReasonOnePerKind)
		got = c.Price(nil)
		wantReason(t, got, "ONGKIR", ReasonNeedsDelivery)
		wantReason(t, c.Price(fee(0)), "ONGKIR", ReasonNoShippingFee)
	})
	t.Run("two vouchers that may not combine", func(t *testing.T) {
		c := PromotionCart{Now: promoNow, Lines: lines, Vouchers: []PromotionVoucherInput{
			voucher("A", off("a", 5000, false)), voucher("ONGKIR", ship)}}
		got := c.Price(fee(9000))
		wantPrice(t, got, 0, 9000)
		wantReason(t, got, "A", ReasonNotCombinable)
	})
	t.Run("unknown, off and used-up codes", func(t *testing.T) {
		one := 1
		off1, used := voucher("OFF", off("a", 5000, true)), voucher("HABIS", off("b", 5000, true))
		off1.Voucher.IsActive = false
		used.Voucher.UsageLimit, used.Voucher.Used = &one, 1
		c := PromotionCart{Now: promoNow, Lines: lines, Vouchers: []PromotionVoucherInput{{Code: "APA"}, off1, used}}
		got := c.Price(nil)
		wantPrice(t, got, 0, 0)
		wantReason(t, got, "APA", ReasonNotFound)
		wantReason(t, got, "OFF", ReasonNotFound)
		wantReason(t, got, "HABIS", ReasonUsedUp)
	})
}

func TestPromotionHintAndChoices(t *testing.T) {
	min := func(id string, spend int64) Promotion {
		return promo(id, RewardFixedAmount, func(p *Promotion) { p.Amount, p.MinSpend = idr(10000), idr(spend) })
	}
	c := PromotionCart{Now: promoNow, Lines: []PromotionLine{line("a", 1, 80000)},
		Autos:  []Promotion{min("far", 500000), min("near", 100000)},
		Offers: []PromotionVoucherInput{voucher("JAUH", min("x", 200000)), voucher("KECIL", promo("s", RewardFixedAmount, func(p *Promotion) { p.Amount = idr(1000) })), voucher("PAS", min("y", 50000))}}
	h := c.Hint()
	if h == nil || h.Promotion.ID != "near" || !h.MissingAmount.Equal(idr(20000)) {
		t.Fatalf("hint = %+v", h)
	}
	got := c.Choices(nil)
	if got[0].Voucher.Code != "PAS" || got[1].Voucher.Code != "KECIL" || got[2].Reason != ReasonMinSpend || !got[2].MissingAmount.Equal(idr(120000)) {
		t.Fatalf("choices = %+v", got)
	}
}

// Whatever the mix, no line goes below zero and shares are whole rupiah.
func TestPromotionSharesStayWithinLines(t *testing.T) {
	autos := []Promotion{
		promo("p", RewardPercentage, func(p *Promotion) { p.Percent, p.IsCombinable = decimal.RequireFromString("33.33"), true }),
		promo("b", RewardBuyXGetY, func(p *Promotion) { p.BuyQuantity, p.GetQuantity, p.IsCombinable = 1, 1, true }),
		promo("f", RewardFixedAmount, func(p *Promotion) { p.Amount, p.IsCombinable = idr(777777), true }),
	}
	for n := int64(1); n < 60; n++ {
		lines := []PromotionLine{line("a", int(n%5)+1, 997*n), line("b", int(n%3)+1, 13*n+1), line("c", 1, 5)}
		c := PromotionCart{Now: promoNow, Lines: lines, Autos: autos}
		got := c.Price(nil)
		per := map[string]decimal.Decimal{}
		for _, a := range got.Applied {
			for id, v := range a.Items {
				if !v.Equal(v.Floor()) || !v.IsPositive() {
					t.Fatalf("share %s", v)
				}
				per[id] = per[id].Add(v)
			}
		}
		for i := range lines {
			if per[lines[i].VariantID].GreaterThan(lines[i].total()) {
				t.Fatalf("n=%d: %s off a line of %s", n, per[lines[i].VariantID], lines[i].total())
			}
		}
	}
}
