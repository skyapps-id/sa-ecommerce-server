package entity

import (
	"strings"
	"testing"
)

func TestNormalizeSpecs(t *testing.T) {
	out, field, _ := NormalizeSpecs([]Spec{
		{Name: " Baterai ", Value: " 5000 mAh ", Translations: map[string]SpecText{"en": {Name: " Battery "}}},
		{Name: "RAM", Value: "8 GB", Translations: map[string]SpecText{"en": {Name: " "}}},
	}, true)
	if field != "" || out[0].Name != "Baterai" || out[0].Value != "5000 mAh" || len(out[1].Translations) != 0 {
		t.Fatalf("specs = %+v, field %q", out, field)
	}
	if en := out[0].Localized("en"); en.Name != "Battery" || en.Value != "5000 mAh" {
		t.Fatalf("english = %+v", en)
	}

	// A category keeps names only.
	out, field, _ = NormalizeSpecs([]Spec{{Name: "RAM", Value: "x", Translations: map[string]SpecText{"en": {Value: "x"}}}}, false)
	if field != "" || out[0].Value != "" || len(out[0].Translations) != 0 {
		t.Fatalf("category specs = %+v, field %q", out, field)
	}

	five := make([]Spec, MaxHighlights+1)
	for i := range five {
		five[i] = Spec{Name: strings.Repeat("a", i+1), Value: "x", IsHighlight: true}
	}
	if _, field, _ := NormalizeSpecs(five[1:], true); field != "" {
		t.Fatalf("%d highlights: field %q", MaxHighlights, field)
	}

	for want, specs := range map[string][]Spec{
		"specs":                         make([]Spec, MaxSpecs+1),
		"specs[4].is_highlight":         five,
		"specs[0].name":                 {{Value: "8 GB"}},
		"specs[0].value":                {{Name: "RAM", Value: " "}},
		"specs[1].name":                 {{Name: "RAM", Value: "8"}, {Name: "ram", Value: "9"}},
		"specs[0].translations.fr":      {{Name: "RAM", Value: "8", Translations: map[string]SpecText{"fr": {}}}},
		"specs[0].translations.en.name": {{Name: "RAM", Value: "8", Translations: map[string]SpecText{"en": {Name: strings.Repeat("a", MaxSpecNameLen+1)}}}},
	} {
		if _, field, _ := NormalizeSpecs(specs, true); field != want {
			t.Errorf("field = %q, want %q", field, want)
		}
	}
}
