// Package slug turns names into URL-safe identifiers.
package slug

import "strings"

// Make lowercases s and keeps only a-z and 0-9, joining runs of anything else
// with a single hyphen: "Baju Pria & Wanita" -> "baju-pria-wanita".
func Make(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	return b.String()
}
