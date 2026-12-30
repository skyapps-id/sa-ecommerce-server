package sandbox

import (
	"context"
	"errors"
	"testing"
	"time"

	"sa-ecommerce/server/internal/ports/shipping"
)

func TestRatesByZoneAndWeight(t *testing.T) {
	c := New("test-secret", "http://api.test/")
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

func TestNotificationIsSigned(t *testing.T) {
	ctx := context.Background()
	c := New("test-secret", "http://api.test/")
	n, err := c.Notify(Body{CourierCode: "kilat", TrackingNo: "KLT1", Status: "delivered"})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := c.ParseNotification(ctx, n)
	if err != nil || ev[0].TrackingNo != "KLT1" || ev[0].CourierCode != "kilat" || ev[0].Status != shipping.StatusDelivered {
		t.Fatalf("event = %+v, %v", ev, err)
	}

	changed := n
	changed.Body = []byte(`{"courier_code":"kilat","tracking_no":"KLT2","status":"delivered"}`)
	if _, err := c.ParseNotification(ctx, changed); !errors.Is(err, shipping.ErrInvalidSignature) {
		t.Fatalf("changed body: %v", err)
	}
	if _, err := New("", "http://api.test").ParseNotification(ctx, n); !errors.Is(err, shipping.ErrInvalidSignature) {
		t.Fatalf("another secret: %v", err)
	}

	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	n, _ = c.Notify(Body{TrackingNo: "KLT1", Status: "picked_up", Location: "Bandung", At: at})
	if ev, err := c.ParseNotification(ctx, n); err != nil || ev[0].Status != "picked_up" || ev[0].Location != "Bandung" || !ev[0].At.Equal(at) {
		t.Fatalf("step = %+v, %v", ev, err)
	}
	// A step the store does not act on.
	n, _ = c.Notify(Body{TrackingNo: "KLT1", Status: "allocated"})
	if ev, err := c.ParseNotification(ctx, n); err != nil || ev[0].Status != shipping.StatusOther {
		t.Fatalf("other step = %+v, %v", ev, err)
	}
	if got := c.SimulatorURL("A/1"); got != "http://api.test/v1/sandbox/shipments?tracking_no=A%2F1" {
		t.Fatalf("url = %s", got)
	}
}
