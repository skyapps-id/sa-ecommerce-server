package token

import "testing"

func TestNew(t *testing.T) {
	a, ha, err := New()
	if err != nil {
		t.Fatal(err)
	}
	b, _, _ := New()
	if a == b {
		t.Fatal("tokens repeat")
	}
	if len(a) != 43 {
		t.Fatalf("len = %d, want 43", len(a))
	}
	if ha != Hash(a) || len(ha) != 64 || ha == a {
		t.Fatalf("hash %q does not match token", ha)
	}
}
