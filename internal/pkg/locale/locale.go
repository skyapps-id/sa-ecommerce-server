// Package locale lists the languages of the store (RFC 0005). Content in the
// default language lives in ordinary columns; the others in translations.
package locale

const (
	ID = "id"
	EN = "en"

	Default = ID
)

// Translated are the languages stored in translations columns.
var Translated = []string{EN}

// IsTranslated reports whether loc is stored in translations.
func IsTranslated(loc string) bool {
	for _, l := range Translated {
		if l == loc {
			return true
		}
	}
	return false
}

// Parse returns loc when the store supports it, otherwise Default.
func Parse(loc string) string {
	if loc == Default || IsTranslated(loc) {
		return loc
	}
	return Default
}
