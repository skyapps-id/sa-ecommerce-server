package entity

import (
	"testing"

	"github.com/shopspring/decimal"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestChannelLabel(t *testing.T) {
	for _, c := range [][3]string{
		{"doku", "VIRTUAL_ACCOUNT_BCA", "VIRTUAL ACCOUNT BCA (Doku)"},
		{"sandbox", "SANDBOX_QRIS", "QRIS (Sandbox)"},
		{"sandbox", "", "Lainnya (Sandbox)"},
		{"doku", "DOKUWALLET", "DOKUWALLET (Doku)"},
	} {
		if got := ChannelLabel(c[0], c[1]); got != c[2] {
			t.Errorf("%s %s = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestChannelFee(t *testing.T) {
	c := PaymentChannel{MdrPercent: dec("0.7"), MdrFlat: dec("1000")}
	// 0.7% of 143.000 is 1.001.
	if got := c.Fee(dec("143000")); !got.Equal(dec("2001")) {
		t.Fatalf("fee = %s", got)
	}
}

func TestSuggestedRefund(t *testing.T) {
	for name, c := range map[string]struct {
		status                      OrderStatus
		total, paid, refunded, want string
	}{
		"cancelled":            {OrderCancelled, "100", "100", "0", "100"},
		"cancelled, part sent": {OrderCancelled, "100", "100", "40", "60"},
		"paid twice":           {OrderProcessing, "100", "200", "0", "100"},
		"paid once":            {OrderPaid, "100", "100", "0", "0"},
		"never below 0":        {OrderPaid, "100", "100", "50", "0"},
	} {
		if got := SuggestedRefund(c.status, dec(c.total), dec(c.paid), dec(c.refunded)); !got.Equal(dec(c.want)) {
			t.Errorf("%s = %s, want %s", name, got, c.want)
		}
	}
}

func TestReconciliationDifference(t *testing.T) {
	r := BankReconciliation{OpeningBalance: dec("1000"), TickedAmount: dec("-250"), StatementBalance: dec("745")}
	if got := r.Difference(); !got.Equal(dec("-5")) {
		t.Fatalf("difference = %s", got)
	}
}
