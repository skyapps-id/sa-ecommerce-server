package slug

import "testing"

func TestMake(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"Baju Pria & Wanita", "baju-pria-wanita"},
		{"  Elektronik  ", "elektronik"},
		{"HP / Tablet 5G", "hp-tablet-5g"},
		{"---", ""},
		{"Sepatu--Anak", "sepatu-anak"},
	}
	for _, tc := range cases {
		if got := Make(tc.in); got != tc.want {
			t.Errorf("Make(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
