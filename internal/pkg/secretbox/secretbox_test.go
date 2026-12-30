package secretbox

import (
	"errors"
	"strings"
	"testing"
)

func TestSealAndOpen(t *testing.T) {
	b, err := New(strings.Repeat("a", 32))
	if err != nil {
		t.Fatal(err)
	}
	s := b.Seal("doku.secret_key", "SK-very-secret")
	if strings.Contains(s, "secret") || s == b.Seal("doku.secret_key", "SK-very-secret") {
		t.Fatal("readable or repeated")
	}
	if got, err := b.Open("doku.secret_key", s); err != nil || got != "SK-very-secret" {
		t.Fatalf("%q, %v", got, err)
	}
	other, _ := New(strings.Repeat("b", 32))
	mid := len(s) / 2
	flip := s[:mid] + string(s[mid]^1) + s[mid+1:]
	for name, try := range map[string]func() (string, error){
		"another field":  func() (string, error) { return b.Open("biteship.api_key", s) },
		"another secret": func() (string, error) { return other.Open("doku.secret_key", s) },
		"changed":        func() (string, error) { return b.Open("doku.secret_key", flip) },
		"plain text":     func() (string, error) { return b.Open("doku.secret_key", "SK-very-secret") },
		"empty":          func() (string, error) { return b.Open("doku.secret_key", "v1:") },
	} {
		if got, err := try(); !errors.Is(err, ErrOpen) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if _, err := New("short"); err == nil {
		t.Error("short secret taken")
	}
}
