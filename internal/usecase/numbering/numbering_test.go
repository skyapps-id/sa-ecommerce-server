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

func TestValidate(t *testing.T) {
	ok := entity.NumberConfig{Prefix: "PB", Format: "{PREFIX}/{YY}{MM}/{SEQ}", Padding: 4, StartNumber: 1, IncrementBy: 1, ResetPeriod: "monthly"}
	cases := []struct {
		name          string
		edit          func(*entity.NumberConfig)
		field, reason string
	}{
		{"valid", func(*entity.NumberConfig) {}, "", ""},
		{"no prefix", func(c *entity.NumberConfig) { c.Prefix, c.Format = "", "{YYYY}{MM}{SEQ}" }, "", ""},
		{"long prefix", func(c *entity.NumberConfig) { c.Prefix = "ABCDEFGHIJKLMNOP" }, "prefix", "too_long"},
		{"token in prefix", func(c *entity.NumberConfig) { c.Prefix = "{SEQ}" }, "prefix", "characters"},
		{"lowercase token", func(c *entity.NumberConfig) { c.Format += "{seq}" }, "format", "unknown_token"},
		{"open brace", func(c *entity.NumberConfig) { c.Format += "{" }, "format", "characters"},
		{"no sequence", func(c *entity.NumberConfig) { c.Format = "{YY}{MM}" }, "format", "seq_once"},
		{"two sequences", func(c *entity.NumberConfig) { c.Format += "{SEQ}" }, "format", "seq_once"},
		{"daily without day", func(c *entity.NumberConfig) { c.ResetPeriod = "daily" }, "format", "needs_day"},
		{"monthly without year", func(c *entity.NumberConfig) { c.Format = "{MM}-{SEQ}" }, "format", "needs_month"},
		{"yearly without year", func(c *entity.NumberConfig) { c.Format, c.ResetPeriod = "{SEQ}", "yearly" }, "format", "needs_year"},
		{"never without date", func(c *entity.NumberConfig) { c.Format, c.ResetPeriod = "{SEQ}", "never" }, "", ""},
		{"unknown reset", func(c *entity.NumberConfig) { c.ResetPeriod = "weekly" }, "reset_period", "range"},
		{"zero start", func(c *entity.NumberConfig) { c.StartNumber = 0 }, "start_number", "range"},
		{"zero step", func(c *entity.NumberConfig) { c.IncrementBy = 0 }, "increment_by", "range"},
		{"padding", func(c *entity.NumberConfig) { c.Padding = 10 }, "padding", "range"},
	}
	for _, tc := range cases {
		c := ok
		tc.edit(&c)
		if f, r := c.Validate(); f != tc.field || r != tc.reason {
			t.Errorf("%s: got %q %q, want %q %q", tc.name, f, r, tc.field, tc.reason)
		}
	}
}
