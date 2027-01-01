package main

import (
	"testing"
	"time"

	"sa-ecommerce/server/internal/pkg/clock"
)

func TestEndOf(t *testing.T) {
	now := time.Date(2027, 2, 1, 0, 30, 0, 0, clock.Jakarta)
	wall = func() time.Time { return now }
	defer func() { wall = time.Now }()
	day := func(m time.Month, d int) time.Time { return time.Date(2027, m, d, 0, 0, 0, 0, clock.Jakarta) }

	for _, c := range []struct {
		until string
		now   bool
		want  time.Time // zero: refused
	}{
		{"", false, day(2, 1)}, // all of yesterday
		{"", true, now},
		{"2027-01-31", false, day(2, 1)},
		{"2027-01-15", false, day(1, 16)},
		{"2027-02-01", false, time.Time{}}, // today is not over
		{"2027-01-15", true, time.Time{}},
		{"15-01-2027", false, time.Time{}},
	} {
		got, err := endOf(c.until, c.now)
		if (err != nil) != c.want.IsZero() || !got.Equal(c.want) {
			t.Errorf("endOf(%q, %v) = %v, %v; want %v", c.until, c.now, got, err, c.want)
		}
	}
}

// A day cut off half-way goes on from its last step, so its plan may not change.
func TestDayPlaysTheSameTwice(t *testing.T) {
	day := time.Date(2027, 1, 9, 0, 0, 0, 0, clock.Jakarta)
	plan := func() []time.Time {
		d := &demo{rng: dice(day, "plan")}
		return d.orderTimes(day)
	}
	a, b := plan(), plan()
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("%d and %d orders", len(a), len(b))
	}
	for i := range a {
		if !a[i].Equal(b[i]) || a[i].Before(day) || !a[i].Before(day.AddDate(0, 0, 1)) {
			t.Fatalf("order %d at %v, then %v", i, a[i], b[i])
		}
	}
}
