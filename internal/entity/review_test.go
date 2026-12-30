package entity

import "testing"

func TestRatingSummary(t *testing.T) {
	for _, c := range []struct {
		stars [5]int
		n     int
		avg   float64
	}{{[5]int{}, 0, 0}, {[5]int{0, 0, 0, 1, 2}, 3, 4.7}, {[5]int{1, 0, 0, 0, 1}, 2, 3}} {
		r := RatingSummary{Stars: c.stars}
		if r.Count() != c.n || r.Average() != c.avg {
			t.Errorf("%v: %d %v, want %d %v", c.stars, r.Count(), r.Average(), c.n, c.avg)
		}
	}
}

func TestPublicAuthor(t *testing.T) {
	for in, want := range map[string]string{"Siti Nur rahma": "Siti R.", " Budi ": "Budi", "": "", "Ayu émilie": "Ayu É."} {
		if got := (&ProductReview{AuthorName: in}).PublicAuthor(); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
