package entity

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"sa-ecommerce/server/internal/pkg/locale"
)

const (
	MaxSpecs        = 50
	MaxHighlights   = 4
	MaxSpecNameLen  = 60
	MaxSpecValueLen = 500
)

// Spec is one row of a product's specifications, such as RAM: 8 GB. On a
// category it is a row to fill in for its products, without a value.
type Spec struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
	// IsHighlight shows the row as a tile above the others. On a category it is
	// what the row starts with in the product form.
	IsHighlight bool `json:"is_highlight,omitempty"`
	// Translations by language other than the default; an empty text falls
	// back to the default one, as "8 GB" needs no translation.
	Translations map[string]SpecText `json:"translations,omitempty"`
}

type SpecText struct {
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
}

func (s Spec) Localized(loc string) Spec {
	t := s.Translations[loc]
	s.Name, s.Value = pick(t.Name, s.Name), pick(t.Value, s.Value)
	return s
}

func localizedSpecs(specs []Spec, loc string) []Spec {
	out := make([]Spec, len(specs))
	for i, s := range specs {
		out[i] = s.Localized(loc)
	}
	return out
}

// NormalizeSpecs trims specs and checks them; withValue is false for a
// category's. A problem comes back as the field, like specs[2].name, and reason.
func NormalizeSpecs(specs []Spec, withValue bool) (out []Spec, field, reason string) {
	if len(specs) > MaxSpecs {
		return nil, "specs", fmt.Sprintf("at most %d rows", MaxSpecs)
	}
	out = make([]Spec, 0, len(specs))
	seen := map[string]bool{}
	highlights := 0
	for i, s := range specs {
		at := func(name string) string { return fmt.Sprintf("specs[%d].%s", i, name) }
		s.Name, s.Value = strings.TrimSpace(s.Name), strings.TrimSpace(s.Value)
		if s.Name == "" || tooLong(s.Name, MaxSpecNameLen) {
			return nil, at("name"), fmt.Sprintf("required, at most %d characters", MaxSpecNameLen)
		}
		if key := strings.ToLower(s.Name); seen[key] {
			return nil, at("name"), "duplicate specification"
		} else {
			seen[key] = true
		}
		if !withValue {
			s.Value = ""
		} else if s.Value == "" || tooLong(s.Value, MaxSpecValueLen) {
			return nil, at("value"), fmt.Sprintf("required, at most %d characters", MaxSpecValueLen)
		}

		if s.IsHighlight {
			if highlights++; highlights > MaxHighlights {
				return nil, at("is_highlight"), fmt.Sprintf("at most %d highlights", MaxHighlights)
			}
		}

		translations := map[string]SpecText{}
		for loc, t := range s.Translations {
			prefix := "translations." + loc
			if !slices.Contains(locale.Translated, loc) {
				return nil, at(prefix), "unsupported language"
			}
			t.Name, t.Value = strings.TrimSpace(t.Name), strings.TrimSpace(t.Value)
			if !withValue {
				t.Value = ""
			}
			if tooLong(t.Name, MaxSpecNameLen) {
				return nil, at(prefix + ".name"), fmt.Sprintf("at most %d characters", MaxSpecNameLen)
			}
			if tooLong(t.Value, MaxSpecValueLen) {
				return nil, at(prefix + ".value"), fmt.Sprintf("at most %d characters", MaxSpecValueLen)
			}
			if t != (SpecText{}) {
				translations[loc] = t
			}
		}
		s.Translations = translations
		out = append(out, s)
	}
	return out, "", ""
}

func tooLong(s string, limit int) bool { return utf8.RuneCountInString(s) > limit }
