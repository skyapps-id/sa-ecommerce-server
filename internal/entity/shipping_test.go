package entity

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestStoreCourierZoneFor(t *testing.T) {
	c := StoreCourier{Zones: []StoreCourierZone{
		{RegionCode: "32", Name: "Jawa Barat", Price: decimal.NewFromInt(30000)},
		{RegionCode: "32.73", Name: "Kota Bandung", Price: decimal.NewFromInt(15000)},
		{RegionCode: "32.73.01", Name: "Sukasari", Price: decimal.NewFromInt(8000)},
		{RegionCode: "", Name: "kosong"},
	}}
	cases := map[string]string{
		"32.73.01.1001": "Sukasari",
		"32.73.02.1001": "Kota Bandung",
		"32.04.01.2001": "Jawa Barat",
		"31.71.01.1001": "",
	}
	for code, want := range cases {
		z, ok := c.ZoneFor(code)
		if want == "" {
			if ok {
				t.Errorf("%s: got zone %q, want none", code, z.Name)
			}
			continue
		}
		if !ok || z.Name != want {
			t.Errorf("%s: got %q (%v), want %q", code, z.Name, ok, want)
		}
	}
}

func TestInRegion(t *testing.T) {
	if !InRegion("32.73", "32.73") || !InRegion("32.73.01", "32") {
		t.Error("nested codes not inside")
	}
	if InRegion("32.73", "32.7") || InRegion("3", "32") {
		t.Error("prefix without a dot boundary matched")
	}
}
