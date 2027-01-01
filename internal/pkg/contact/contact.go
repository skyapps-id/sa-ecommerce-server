// Package contact tidies emails and Indonesian phone numbers before they are
// stored or compared.
package contact

import (
	"net/mail"
	"strings"
)

// MaxEmailLen is the practical limit for an address (RFC 5321).
const MaxEmailLen = 254

// NormalizeEmail trims and lowercases; ok is false for anything that is not a
// bare address such as "a@b.id".
func NormalizeEmail(s string) (string, bool) {
	e := strings.ToLower(strings.TrimSpace(s))
	if e == "" || len(e) > MaxEmailLen {
		return e, false
	}
	addr, err := mail.ParseAddress(e)
	if err != nil || addr.Address != e || addr.Name != "" {
		return e, false
	}
	at := strings.LastIndexByte(e, '@')
	if at < 1 || !strings.Contains(e[at+1:], ".") {
		return e, false
	}
	return e, true
}

// NormalizePhone drops spaces, dashes, dots and brackets. ok is false unless
// what is left is 8–15 digits with an optional leading "+".
func NormalizePhone(s string) (string, bool) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(s) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '.' || r == '(' || r == ')':
		default:
			return s, false
		}
	}
	p := b.String()
	digits := strings.TrimPrefix(p, "+")
	if len(digits) < 8 || len(digits) > 15 {
		return p, false
	}
	return p, true
}

// PhoneKey is what two ways of writing one Indonesian number share: +62812…,
// 62812… and 0812… all give 812….
func PhoneKey(s string) string {
	d := strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, s)
	if k, ok := strings.CutPrefix(d, "62"); ok {
		return k
	}
	return strings.TrimPrefix(d, "0")
}
