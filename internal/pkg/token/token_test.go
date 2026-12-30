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

func TestSign(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	raw := Sign(key, "reset_password", "abc")
	if id, ok := Open(key, "reset_password", raw); !ok || id != "abc" {
		t.Fatalf("open = %q %v", id, ok)
	}
	for _, bad := range []string{"", "abc", "abc.", "abd" + raw[3:], raw + "x"} {
		if _, ok := Open(key, "reset_password", bad); ok {
			t.Errorf("%q opened", bad)
		}
	}
	if _, ok := Open(key, "verify_email", raw); ok {
		t.Error("opened for another purpose")
	}
	if _, ok := Open([]byte("other"), "reset_password", raw); ok {
		t.Error("opened with another secret")
	}
}
