package sandbox

import (
	"context"
	"testing"

	"sa-ecommerce/server/internal/ports/shipping"
)

func TestRatesByZoneAndWeight(t *testing.T) {
	c := New()
	bandung := shipping.Location{RegionCode: "32.73.01.1001"}
	bogor := shipping.Location{RegionCode: "32.01.01.2001"}
	jakarta := shipping.Location{RegionCode: "31.71.01.1001"}
	medan := shipping.Location{RegionCode: "12.71.01.1001"}

	price := func(to shipping.Location, grams int, code string) int64 {
		rates, err := c.Rates(context.Background(), shipping.RateRequest{Origin: bandung, Destination: to, WeightGram: grams})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rates {
			if r.CourierCode+"/"+r.ServiceCode == code {
				return r.Price.IntPart()
			}
		}
		t.Fatalf("no %s rate", code)
		return 0
	}
	if got := price(bogor, 500, "kilat/REG"); got != 9000 {
		t.Errorf("same province 0.5 kg = %d, want 9000", got)
	}
	if got := price(jakarta, 1001, "kilat/REG"); got != 32000 {
		t.Errorf("same island 1.001 kg = %d, want 2 x 16000", got)
	}
	if got := price(medan, 1000, "kilat/REG"); got != 34000 {
		t.Errorf("other island = %d, want 34000", got)
	}
	if got := price(bogor, 1000, "hemat/CARGO"); got != 125000 {
		t.Errorf("cargo charges at least 5 kg: %d", got)
	}
}
