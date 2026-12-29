package barcode

import (
	"slices"
	"testing"
)

func TestIs(t *testing.T) {
	for s, want := range map[string]bool{
		"12345670": true, "036000291452": true, "8991234567890": true, "18991234567897": true,
		"": false, "1234567": false, "123456789": false, "89912345678AB": false, "PRH-019-1": false,
		"8991234 67890": false,
	} {
		if Is(s) != want {
			t.Errorf("Is(%q) = %v", s, !want)
		}
	}
}

func TestForms(t *testing.T) {
	for s, want := range map[string][]string{
		"036000291452":  {"036000291452", "0036000291452"},
		"0036000291452": {"0036000291452", "036000291452"},
		"8991234567890": {"8991234567890"},
		"12345670":      {"12345670"},
	} {
		if got := Forms(s); !slices.Equal(got, want) {
			t.Errorf("Forms(%q) = %v", s, got)
		}
	}
}
