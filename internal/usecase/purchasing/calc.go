package purchasing

import (
	"fmt"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
)

// CalcLine is one purchase line as the calculation needs it.
type CalcLine struct {
	Qty           decimal.Decimal
	BonusQty      decimal.Decimal
	Factor        decimal.Decimal
	UnitPrice     decimal.Decimal
	DiscountKind  entity.DiscountKind
	DiscountValue decimal.Decimal
	TaxRate       decimal.Decimal
}

type CalcInput struct {
	Lines         []CalcLine
	DiscountKind  entity.DiscountKind
	DiscountValue decimal.Decimal
	Shipping      decimal.Decimal
	TaxMode       entity.TaxMode
	TaxInvoice    *decimal.Decimal
	// PKP: input VAT is credited, so it stays out of the cost.
	PKP bool
}

type CalcLineResult struct {
	// Gross = round(qty × unit price); Net = Gross − line discount.
	Gross        decimal.Decimal
	LineDiscount decimal.Decimal
	Net          decimal.Decimal
	// NoteDiscount is this line's share of the invoice discount; Amount = Net − NoteDiscount.
	NoteDiscount decimal.Decimal
	Amount       decimal.Decimal
	Tax          decimal.Decimal
	Shipping     decimal.Decimal
	// Cost goes into stock; UnitCostBase = Cost ÷ ((qty + bonus) × factor).
	Cost         decimal.Decimal
	UnitCostBase decimal.Decimal
}

type CalcResult struct {
	Lines []CalcLineResult
	// Subtotal = Σ Net; Discount is the invoice discount.
	Subtotal      decimal.Decimal
	Discount      decimal.Decimal
	Tax           decimal.Decimal
	TaxAdjustment decimal.Decimal
	Shipping      decimal.Decimal
	Total         decimal.Decimal
}

var hundred = decimal.NewFromInt(100)

func round(d decimal.Decimal) decimal.Decimal { return d.Round(money.Decimals) }

// discount is a discount of kind on base, refused above the base.
func discount(kind entity.DiscountKind, value, base decimal.Decimal, field string) (decimal.Decimal, error) {
	if value.IsNegative() {
		return decimal.Zero, invalid(field, "not below 0")
	}
	d := value
	if kind == entity.DiscountPercent {
		if value.GreaterThan(hundred) {
			return decimal.Zero, invalid(field, "at most 100%")
		}
		d = round(base.Mul(value).Div(hundred))
	}
	if !money.Valid(d) {
		return decimal.Zero, invalid(field, "whole rupiah")
	}
	if d.GreaterThan(base) {
		return decimal.Zero, invalid(field, "more than the amount it discounts")
	}
	return d, nil
}

// allocate splits total over weights proportionally, whole rupiah; the
// rounding rest goes to the largest weight. With no weight, the first line takes it.
func allocate(total decimal.Decimal, weights []decimal.Decimal) []decimal.Decimal {
	out := make([]decimal.Decimal, len(weights))
	if len(weights) == 0 || total.IsZero() {
		return out
	}
	sum := decimal.Zero
	largest := 0
	for i, w := range weights {
		sum = sum.Add(w)
		if w.GreaterThan(weights[largest]) {
			largest = i
		}
	}
	if sum.IsZero() {
		out[0] = total
		return out
	}
	given := decimal.Zero
	for i, w := range weights {
		out[i] = total.Mul(w).Div(sum).Truncate(money.Decimals)
		given = given.Add(out[i])
	}
	out[largest] = out[largest].Add(total.Sub(given))
	return out
}

// Calculate is RFC 0011 §3, the single source of every purchase amount: the
// form's preview and posting both use it.
func Calculate(in CalcInput) (*CalcResult, error) {
	n := len(in.Lines)
	res := &CalcResult{Lines: make([]CalcLineResult, n), Shipping: in.Shipping}
	if in.Shipping.IsNegative() || !money.Valid(in.Shipping) {
		return nil, invalid("shipping_amount", "whole rupiah, not below 0")
	}
	nets := make([]decimal.Decimal, n)
	for i, l := range in.Lines {
		field := fmt.Sprintf("lines[%d]", i)
		if l.UnitPrice.IsNegative() {
			return nil, invalid(field+".unit_price", "not below 0")
		}
		if l.TaxRate.IsNegative() || l.TaxRate.GreaterThan(hundred) {
			return nil, invalid(field+".tax_rate", "between 0 and 100")
		}
		r := &res.Lines[i]
		r.Gross = round(l.Qty.Mul(l.UnitPrice))
		d, err := discount(l.DiscountKind, l.DiscountValue, r.Gross, field+".discount_value")
		if err != nil {
			return nil, err
		}
		r.LineDiscount, r.Net = d, r.Gross.Sub(d)
		nets[i] = r.Net
		res.Subtotal = res.Subtotal.Add(r.Net)
	}
	d, err := discount(in.DiscountKind, in.DiscountValue, res.Subtotal, "discount_value")
	if err != nil {
		return nil, err
	}
	res.Discount = d
	amounts := make([]decimal.Decimal, n)
	for i, share := range allocate(d, nets) {
		r := &res.Lines[i]
		r.NoteDiscount, r.Amount = share, r.Net.Sub(share)
		amounts[i] = r.Amount
	}

	for i := range res.Lines {
		r, rate := &res.Lines[i], in.Lines[i].TaxRate
		switch in.TaxMode {
		case entity.TaxExcluded:
			r.Tax = round(r.Amount.Mul(rate).Div(hundred))
		case entity.TaxIncluded:
			r.Tax = round(r.Amount.Mul(rate).Div(hundred.Add(rate)))
		}
		res.Tax = res.Tax.Add(r.Tax)
	}
	if in.TaxInvoice != nil && in.TaxMode != entity.TaxNone {
		if in.TaxInvoice.IsNegative() || !money.Valid(*in.TaxInvoice) {
			return nil, invalid("tax_invoice_amount", "whole rupiah, not below 0")
		}
		res.TaxAdjustment = in.TaxInvoice.Sub(res.Tax)
		for i, share := range allocate(res.TaxAdjustment, amounts) {
			res.Lines[i].Tax = res.Lines[i].Tax.Add(share)
		}
		res.Tax = *in.TaxInvoice
	}

	for i, share := range allocate(in.Shipping, amounts) {
		r, l := &res.Lines[i], in.Lines[i]
		r.Shipping = share
		r.Cost = r.Amount.Add(share)
		if in.TaxMode == entity.TaxIncluded {
			r.Cost = r.Cost.Sub(r.Tax)
		}
		if !in.PKP && in.TaxMode != entity.TaxNone {
			r.Cost = r.Cost.Add(r.Tax)
		}
		units := l.Qty.Add(l.BonusQty).Mul(l.Factor)
		if units.Sign() > 0 {
			r.UnitCostBase = r.Cost.Div(units).Round(4)
		}
	}

	res.Total = res.Subtotal.Sub(res.Discount).Add(res.Shipping)
	if in.TaxMode == entity.TaxExcluded {
		res.Total = res.Total.Add(res.Tax)
	}
	return res, nil
}
