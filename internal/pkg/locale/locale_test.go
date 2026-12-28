package locale

import "testing"

func TestParse(t *testing.T) {
	for in, want := range map[string]string{"id": "id", "en": "en", "": "id", "fr": "id", "EN": "id"} {
		if got := Parse(in); got != want {
			t.Errorf("Parse(%q) = %q, want %q", in, got, want)
		}
	}
}
