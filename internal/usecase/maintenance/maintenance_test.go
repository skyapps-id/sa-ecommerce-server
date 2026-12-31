package maintenance

import (
	"slices"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
)

func TestLastDue(t *testing.T) {
	for now, want := range map[string]string{
		"2026-12-31 01:59": "2026-12-30 02:00",
		"2026-12-31 02:00": "2026-12-31 02:00",
		"2026-12-31 23:00": "2026-12-31 02:00",
	} {
		at, err := time.ParseInLocation("2006-01-02 15:04", now, clock.Jakarta)
		if err != nil {
			t.Fatal(err)
		}
		if got := lastDue(at.UTC()).Format("2006-01-02 15:04"); got != want {
			t.Errorf("at %s: %s, want %s", now, got, want)
		}
	}
}

func TestEmptied(t *testing.T) {
	some, all := emptied(entity.PurgeTransactions), emptied(entity.PurgeAll)
	for _, kept := range []string{"admins", "regions", "migrations", "audit_logs", "warehouses", "cash_accounts", "sessions"} {
		if slices.Contains(all, kept) {
			t.Errorf("%s is truncated", kept)
		}
	}
	for _, kept := range []string{"products", "customers", "suppliers", "store_settings", "promotions"} {
		if slices.Contains(some, kept) || !slices.Contains(all, kept) {
			t.Errorf("%s: wrong category", kept)
		}
	}
	if got := unknown([]string{"orders", "new_table"}); !slices.Equal(got, []string{"new_table"}) {
		t.Errorf("unknown = %v", got)
	}
}
