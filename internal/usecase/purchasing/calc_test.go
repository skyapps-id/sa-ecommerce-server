package purchasing

import (
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func line(qty, price string) CalcLine {
	return CalcLine{Qty: d(qty), Factor: decimal.NewFromInt(1), UnitPrice: d(price), DiscountKind: entity.DiscountAmount,
		TaxRate: d("11")}
}

func eq(t *testing.T, what string, got decimal.Decimal, want string) {
	t.Helper()
	if !got.Equal(d(want)) {
		t.Errorf("%s = %s, want %s", what, got, want)
	}
}

func TestCalculateNoTax(t *testing.T) {
	a, b := line("10", "1000"), line("5", "3000")
	b.DiscountKind, b.DiscountValue = entity.DiscountPercent, d("10") // 15000 − 1500
	res, err := Calculate(CalcInput{Lines: []CalcLine{a, b}, DiscountKind: entity.DiscountAmount,
		DiscountValue: d("1000"), Shipping: d("2300"), TaxMode: entity.TaxNone})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "subtotal", res.Subtotal, "23500")
	// 1000 over 10000 : 13500 → 425 / 574 (+1 rest to the larger line).
	eq(t, "note discount a", res.Lines[0].NoteDiscount, "425")
	eq(t, "note discount b", res.Lines[1].NoteDiscount, "575")
	eq(t, "total", res.Total, "24800")
	sumCost := res.Lines[0].Cost.Add(res.Lines[1].Cost)
	eq(t, "Σ cost = total without tax", sumCost, "24800")
	eq(t, "unit cost a", res.Lines[0].UnitCostBase, res.Lines[0].Cost.Div(d("10")).Round(4).String())
}

func TestCalculateExcludedTaxPKP(t *testing.T) {
	in := CalcInput{Lines: []CalcLine{line("10", "10000")}, DiscountKind: entity.DiscountAmount,
		TaxMode: entity.TaxExcluded, PKP: true}
	res, err := Calculate(in)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "tax", res.Tax, "11000")
	eq(t, "total", res.Total, "111000")
	eq(t, "cost (VAT credited)", res.Lines[0].Cost, "100000")

	in.PKP = false
	res, _ = Calculate(in)
	eq(t, "cost (VAT is a cost)", res.Lines[0].Cost, "111000")
	eq(t, "unit cost", res.Lines[0].UnitCostBase, "11100")
}

func TestCalculateIncludedTax(t *testing.T) {
	in := CalcInput{Lines: []CalcLine{line("1", "111000")}, DiscountKind: entity.DiscountAmount,
		TaxMode: entity.TaxIncluded, PKP: true}
	res, err := Calculate(in)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "tax inside the price", res.Lines[0].Tax, "11000")
	eq(t, "total unchanged", res.Total, "111000")
	eq(t, "cost without VAT", res.Lines[0].Cost, "100000")
	in.PKP = false
	res, _ = Calculate(in)
	eq(t, "non-PKP cost", res.Lines[0].Cost, "111000")
}

func TestCalculateTaxInvoiceAdjustment(t *testing.T) {
	inv := d("1100")
	res, err := Calculate(CalcInput{Lines: []CalcLine{line("3", "3333"), line("1", "1")},
		DiscountKind: entity.DiscountAmount, TaxMode: entity.TaxExcluded, TaxInvoice: &inv, PKP: true})
	if err != nil {
		t.Fatal(err)
	}
	// 9999 × 11% = 1100 (rounded), 1 × 11% = 0 → no difference.
	eq(t, "adjustment", res.TaxAdjustment, "0")
	inv = d("1105")
	res, _ = Calculate(CalcInput{Lines: []CalcLine{line("3", "3333"), line("1", "1")},
		DiscountKind: entity.DiscountAmount, TaxMode: entity.TaxExcluded, TaxInvoice: &inv, PKP: true})
	eq(t, "adjustment", res.TaxAdjustment, "5")
	eq(t, "tax = invoice", res.Tax, "1105")
	eq(t, "line taxes add up", res.Lines[0].Tax.Add(res.Lines[1].Tax), "1105")
	eq(t, "total", res.Total, "11105")
}

func TestCalculateBonusLowersUnitCost(t *testing.T) {
	l := line("10", "1200")
	l.BonusQty = d("2")
	l.Factor = d("12") // a box of 12
	res, err := Calculate(CalcInput{Lines: []CalcLine{l}, DiscountKind: entity.DiscountAmount, TaxMode: entity.TaxNone})
	if err != nil {
		t.Fatal(err)
	}
	// 12000 over 12 boxes × 12 = 144 pieces.
	eq(t, "unit cost base", res.Lines[0].UnitCostBase, "83.3333")
}

func TestCalculateRefusesBadDiscounts(t *testing.T) {
	l := line("1", "1000")
	l.DiscountValue = d("1001")
	if _, err := Calculate(CalcInput{Lines: []CalcLine{l}, DiscountKind: entity.DiscountAmount}); err == nil {
		t.Error("line discount above its amount was accepted")
	}
	if _, err := Calculate(CalcInput{Lines: []CalcLine{line("1", "1000")}, DiscountKind: entity.DiscountPercent,
		DiscountValue: d("101")}); err == nil {
		t.Error("discount above 100% was accepted")
	}
}

func TestAllocateKeepsTheTotal(t *testing.T) {
	got := allocate(d("100"), []decimal.Decimal{d("1"), d("1"), d("1")})
	sum := got[0].Add(got[1]).Add(got[2])
	eq(t, "sum", sum, "100")
	got = allocate(d("-7"), []decimal.Decimal{d("3"), d("5")})
	eq(t, "negative sum", got[0].Add(got[1]), "-7")
	got = allocate(d("9"), []decimal.Decimal{d("0"), d("0")})
	eq(t, "no weight → first", got[0], "9")
}
