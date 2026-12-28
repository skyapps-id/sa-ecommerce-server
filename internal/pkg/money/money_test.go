package money

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestValid(t *testing.T) {
	cases := map[string]bool{"75000": true, "75000.00": true, "75000.5": false, "0.1": false}
	for in, want := range cases {
		if got := Valid(decimal.RequireFromString(in)); got != want {
			t.Errorf("Valid(%s) = %v, want %v", in, got, want)
		}
	}
}

func TestString(t *testing.T) {
	if got := String(decimal.RequireFromString("75000.00")); got != "75000" {
		t.Errorf("String = %q", got)
	}
	if StringPtr(nil) != nil {
		t.Error("StringPtr(nil) should be nil")
	}
}

// The reason for decimal: 0.1 + 0.2 is exact.
func TestNoFloatDrift(t *testing.T) {
	sum := decimal.RequireFromString("0.1").Add(decimal.RequireFromString("0.2"))
	if !sum.Equal(decimal.RequireFromString("0.3")) {
		t.Errorf("sum = %s", sum)
	}
}
