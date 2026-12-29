package numbering

import (
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
)

func TestFormatNumber(t *testing.T) {
	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		c    entity.NumberConfig
		seq  int
		want string
		key  string
	}{
		{entity.NumberConfig{Prefix: "ADJ", Format: "{PREFIX}-{YYYY}-{SEQ}", Padding: 5, ResetPeriod: "yearly"}, 7, "ADJ-2026-00007", "2026"},
		{entity.NumberConfig{Prefix: "TRF", Format: "{PREFIX}/{YY}{MM}/{SEQ}", Padding: 3, ResetPeriod: "monthly"}, 12, "TRF/2612/012", "2026-12"},
		{entity.NumberConfig{Prefix: "OPN", Format: "{PREFIX}{YYYY}{MM}{DD}-{SEQ}", Padding: 2, ResetPeriod: "daily"}, 123, "OPN20261229-123", "2026-12-29"},
		{entity.NumberConfig{Prefix: "X", Format: "{PREFIX}{SEQ}", Padding: 4, ResetPeriod: "never"}, 1, "X0001", "ALL"},
	}
	for _, tc := range cases {
		if got := tc.c.FormatNumber(tc.seq, day); got != tc.want {
			t.Errorf("FormatNumber = %q, want %q", got, tc.want)
		}
		if got := tc.c.PeriodKey(day); got != tc.key {
			t.Errorf("PeriodKey = %q, want %q", got, tc.key)
		}
	}
}
