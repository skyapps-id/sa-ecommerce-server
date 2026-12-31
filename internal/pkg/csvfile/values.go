package csvfile

import (
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Reasons a cell cannot be used. The UI translates them.
const (
	Required    = "required"
	NotNumber   = "number"
	Ambiguous   = "ambiguous_number"
	NotYesNo    = "yes_no"
	NotDate     = "date"
	NotFound    = "not_found"
	Taken       = "taken"
	Duplicate   = "duplicate"
	Locked      = "locked"
	Wrong       = "invalid"
	Shortened   = "scientific"
	TooManyCell = "too_many_cells"
)

var (
	scientific = regexp.MustCompile(`^\d([.,]\d+)?[eE]\+\d+$`)
	plain      = regexp.MustCompile(`^-?\d+$`)
	fraction   = regexp.MustCompile(`^-?\d+[.,]\d+$`)
	// grouped is 10.000 or 1,250,000, with cents or without.
	groupedDot   = regexp.MustCompile(`^-?[1-9]\d{0,2}(\.\d{3})+(,\d{1,2})?$`)
	groupedComma = regexp.MustCompile(`^-?[1-9]\d{0,2}(,\d{3})+(\.\d{1,2})?$`)
	oneGroup     = regexp.MustCompile(`^-?[1-9]\d{0,2}[.,]\d{3}$`)
)

// Money reads a rupiah amount; "Rp 10.000" is ten thousand, as nobody writes a
// tenth of a rupiah with three digits. The reason is "" when it is fine.
func Money(s string) (decimal.Decimal, string) {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\u00a0", " ")
	if len(s) > 2 && strings.EqualFold(s[:2], "rp") {
		s = strings.TrimPrefix(s[2:], ".")
	}
	s = strings.TrimSuffix(strings.ReplaceAll(s, " ", ""), ",-")
	return number(s)
}

// Quantity reads a number that may have decimals. There 1.000 may be one or a
// thousand, so it is refused rather than guessed.
func Quantity(s string) (decimal.Decimal, string) {
	s = strings.TrimSpace(s)
	if oneGroup.MatchString(s) {
		return decimal.Zero, Ambiguous
	}
	return number(s)
}

func number(s string) (decimal.Decimal, string) {
	switch {
	case plain.MatchString(s):
	case groupedDot.MatchString(s):
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	case groupedComma.MatchString(s):
		s = strings.ReplaceAll(s, ",", "")
	case fraction.MatchString(s):
		s = strings.ReplaceAll(s, ",", ".")
	default:
		return decimal.Zero, NotNumber
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, NotNumber
	}
	return d, ""
}

// Bool reads yes and no in Indonesian and English.
func Bool(s string) (bool, string) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "ya", "yes", "y", "aktif", "active":
		return true, ""
	case "0", "false", "tidak", "no", "n", "nonaktif", "inactive":
		return false, ""
	}
	return false, NotYesNo
}

// Date reads 2026-12-31 and, as Excel rewrites it here, 31/12/2026: the day
// comes first.
func Date(s string) (time.Time, string) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", "2/1/2006", "2-1-2006"} {
		if t, err := time.Parse(layout, s); err == nil && t.Year() >= 2000 && t.Year() < 2200 {
			return t, ""
		}
	}
	return time.Time{}, NotDate
}
