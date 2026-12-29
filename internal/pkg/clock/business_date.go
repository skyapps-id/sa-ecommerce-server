package clock

import "time"

// Jakarta is the store's time zone (WIB).
var Jakarta = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
		return loc
	}
	return time.FixedZone("WIB", 7*60*60)
}()

// BusinessDate is the calendar day of t in Jakarta, as midnight UTC: the date
// stock and cash documents are booked on (RFC 0010 §3).
func BusinessDate(t time.Time) time.Time {
	y, m, d := t.In(Jakarta).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Today is BusinessDate(Now()).
func Today() time.Time { return BusinessDate(Now()) }
