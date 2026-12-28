// Package money keeps rupiah amounts in shopspring/decimal so arithmetic
// (discounts, tax, totals) never goes through float. The database stores
// numeric(18,2); JSON carries decimal strings ("75000").
package money

import "github.com/shopspring/decimal"

// Decimals is how many decimal places a rupiah amount may have. Payment
// gateways such as Midtrans only accept whole rupiah.
const Decimals int32 = 0

// Valid reports whether d has no more than Decimals decimal places.
func Valid(d decimal.Decimal) bool {
	return d.Equal(d.Truncate(Decimals))
}

// String renders d with exactly Decimals places: "75000".
func String(d decimal.Decimal) string {
	return d.StringFixed(Decimals)
}

// StringPtr renders a nullable amount.
func StringPtr(d *decimal.Decimal) *string {
	if d == nil {
		return nil
	}
	s := String(*d)
	return &s
}
