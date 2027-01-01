package entity

import (
	"testing"

	"github.com/shopspring/decimal"
)

// Whatever the total ends in, the code has three digits and the amount to send
// neither looks rounded nor is someone else's.
func TestTransferCode(t *testing.T) {
	for _, total := range []int64{150000, 150045, 150005, 149999, 10000, 10001, 1234567890} {
		bill, taken := decimal.NewFromInt(total), map[string]bool{}
		n := 0
		for from := 0; ; from += 37 {
			code, ok := TransferCode(bill, taken, from)
			if !ok {
				break
			}
			amount := bill.Sub(decimal.NewFromInt(int64(code)))
			if code < 100 || code > 999 || amount.IntPart()%100 == 0 || taken[amount.String()] {
				t.Fatalf("%d: code %d asks for %s", total, code, amount)
			}
			taken[amount.String()] = true
			n++
		}
		if n != 891 {
			t.Errorf("%d has %d codes, want 891", total, n)
		}
	}
}
