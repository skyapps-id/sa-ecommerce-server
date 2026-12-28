package ratelimit

import (
	"testing"
	"time"

	"sa-ecommerce/server/internal/pkg/clock"
)

func TestLimiter(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	clock.Set(func() time.Time { return now })
	defer clock.Set(nil)

	l := New(2, time.Minute)
	l.Hit("a")
	if b, _ := l.Blocked("a"); b {
		t.Fatal("blocked after 1 hit")
	}
	l.Hit("a")
	b, wait := l.Blocked("a")
	if !b || wait != time.Minute {
		t.Fatalf("blocked=%v wait=%v, want true 1m", b, wait)
	}
	if b, _ := l.Blocked("b"); b {
		t.Fatal("other key blocked")
	}

	now = now.Add(time.Minute)
	if b, _ := l.Blocked("a"); b {
		t.Fatal("still blocked after the window")
	}

	l.Hit("a")
	l.Hit("a")
	l.Reset("a")
	if b, _ := l.Blocked("a"); b {
		t.Fatal("blocked after reset")
	}
}
