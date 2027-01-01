package contact

import "testing"

func TestNormalizeEmail(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"  Budi@Example.COM ", "budi@example.com", true},
		{"a.b+tag@toko.co.id", "a.b+tag@toko.co.id", true},
		{"budi", "budi", false},
		{"budi@localhost", "budi@localhost", false},
		{"Budi <budi@example.com>", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := NormalizeEmail(c.in)
		if ok != c.ok || (c.ok && got != c.want) {
			t.Errorf("NormalizeEmail(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestNormalizePhone(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"0812-3456-7890", "081234567890", true},
		{"+62 812 3456 7890", "+6281234567890", true},
		{"(021) 555.1234", "0215551234", true},
		{"12345", "", false},
		{"0812abc", "", false},
		{"62+812345678", "", false},
	}
	for _, c := range cases {
		got, ok := NormalizePhone(c.in)
		if ok != c.ok || (c.ok && got != c.want) {
			t.Errorf("NormalizePhone(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestPhoneKey(t *testing.T) {
	for _, p := range []string{"0812-3456-789", "+62 812 3456 789", "628123456789"} {
		if k := PhoneKey(p); k != "8123456789" {
			t.Errorf("PhoneKey(%q) = %q", p, k)
		}
	}
}
