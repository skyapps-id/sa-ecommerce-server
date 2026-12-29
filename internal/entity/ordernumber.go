package entity

import (
	"regexp"
	"strings"
	"time"
)

const (
	minRandomLength = 5
	maxRandomLength = 10
	// maxOrderNumberLen leaves room for "-P<n>" within the 50 characters
	// payment gateways accept.
	maxOrderNumberLen = 30
)

// OrderNumberFormat is how online orders are numbered (RFC 0010 §10). The
// number has a random part instead of a counter: shoppers see it, and must not
// learn from it how many orders the store gets.
type OrderNumberFormat struct {
	Prefix       string `json:"prefix"`
	Format       string `json:"format"`
	RandomLength int    `json:"random_length"`
}

func DefaultOrderNumberFormat() OrderNumberFormat {
	return OrderNumberFormat{Prefix: "SA", Format: "{PREFIX}-{YY}{MM}{DD}-{RAND}", RandomLength: 5}
}

// orderNumberText is what may stand between tokens: the number is part of the
// order page's URL and of the gateway's invoice number.
var orderNumberText = regexp.MustCompile(`^[A-Z0-9-]*$`)

// Clean trims the format and puts it in capitals, like every order number.
func (f *OrderNumberFormat) Clean() {
	f.Prefix = strings.ToUpper(strings.TrimSpace(f.Prefix))
	f.Format = strings.ToUpper(strings.TrimSpace(f.Format))
}

// Validate returns the offending field and a reason code, or "".
func (f *OrderNumberFormat) Validate() (field, reason string) {
	switch {
	case len(f.Prefix) > maxPrefixLen:
		return "prefix", "too_long"
	case !orderNumberText.MatchString(f.Prefix):
		return "prefix", "characters"
	case len(f.Format) > maxFormatLen:
		return "format", "too_long"
	case f.RandomLength < minRandomLength || f.RandomLength > maxRandomLength:
		return "random_length", "range"
	}
	for _, tok := range numberToken.FindAllString(f.Format, -1) {
		if tok == "{SEQ}" || tok != "{RAND}" && !numberTokens[tok] {
			return "format", "unknown_token"
		}
	}
	if !orderNumberText.MatchString(numberToken.ReplaceAllString(f.Format, "")) {
		return "format", "characters"
	}
	if strings.Count(f.Format, "{RAND}") != 1 {
		return "format", "rand_once"
	}
	if len(f.Render(strings.Repeat("X", f.RandomLength), time.Time{})) > maxOrderNumberLen {
		return "format", "too_long"
	}
	return "", ""
}

// Render is the order number with this random part on day (WIB).
func (f *OrderNumberFormat) Render(random string, day time.Time) string {
	return renderNumber(f.Format, f.Prefix, day, "{RAND}", random)
}
