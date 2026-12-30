package biteship

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/shipping"
)

func carrier(t *testing.T, h http.HandlerFunc) *Carrier {
	t.Helper()
	c, err := New(Config{APIKey: "key-1", WebhookSecret: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "key-1" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	c.url = srv.URL
	return c
}

func at(lat, lng float64) shipping.Location {
	return shipping.Location{PostalCode: "40153", Village: "Gegerkalong", Latitude: &lat, Longitude: &lng}
}

func booking() shipping.BookingRequest {
	return shipping.BookingRequest{Reference: "SA-1-S1", CourierCode: "jne", ServiceCode: "reg",
		Sender:    shipping.Party{Name: "Toko", Phone: "0812", Address: "Jl. A 1", Location: at(-6.9, 107.6)},
		Recipient: shipping.Party{Name: "Siti", Phone: "0813", Address: "Jl. B 2", Location: at(-6.2, 106.8)},
		Items:     []shipping.BookingItem{{Name: "Kaos", Price: decimal.NewFromInt(50000), Quantity: 2, WeightGram: 200}}}
}

func TestRates(t *testing.T) {
	var sent map[string]any
	c := carrier(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_, _ = io.WriteString(w, `{"success":true,"pricing":[
{"courier_code":"jne","courier_name":"JNE","courier_service_code":"reg","courier_service_name":"Reguler","price":11000,"shipment_duration_range":"2 - 3","shipment_duration_unit":"days","available_collection_method":["pickup"]},
{"courier_code":"gojek","courier_name":"Gojek","courier_service_code":"instant","courier_service_name":"Instant","price":25000,"shipment_duration_range":"1 - 3","shipment_duration_unit":"hours","available_collection_method":["pickup"]},
{"courier_code":"sicepat","courier_name":"SiCepat","courier_service_code":"best","courier_service_name":"Besok","price":9000,"available_collection_method":["drop_off"]}]}`)
	})
	got, err := c.Rates(context.Background(), shipping.RateRequest{Origin: at(-6.9, 107.6), Destination: at(-6.2, 106.8),
		WeightGram: 700, Value: decimal.NewFromInt(125000), Couriers: []string{"jne", "gojek"}})
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
	if got[0].ServiceCode != "reg" || !got[0].Price.Equal(decimal.NewFromInt(11000)) || got[0].Etd != "2-3" || got[1].Etd != "1-3 jam" {
		t.Fatalf("rates = %+v", got)
	}
	if sent["couriers"] != "jne,gojek" || sent["origin_postal_code"] != 40153.0 || sent["destination_latitude"] != -6.2 {
		t.Fatalf("sent %v", sent)
	}
}

const booked = `{"success":true,"id":"B1","status":"confirmed","price":11000,"courier":{"waybill_id":"W1","link":"https://biteship.com/t/1","company":"jne"}}`

func TestBook(t *testing.T) {
	var sent map[string]any
	c := carrier(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_, _ = io.WriteString(w, booked)
	})
	b, err := c.Book(context.Background(), booking())
	if err != nil || b.Ref != "B1" || b.TrackingNo != "W1" || !b.Price.Equal(decimal.NewFromInt(11000)) || b.TrackURL == "" {
		t.Fatalf("%+v, %v", b, err)
	}
	if sent["reference_id"] != "SA-1-S1" || sent["origin_collection_method"] != "pickup" || sent["destination_address"] != "Jl. B 2, Gegerkalong, 40153" {
		t.Fatalf("sent %v", sent)
	}
}

func TestBookAgainFindsTheFirst(t *testing.T) {
	c := carrier(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/orders/B1" {
			_, _ = io.WriteString(w, booked)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"success":false,"error":"used","code":40002060,"details":{"order_id":"B1"}}`)
	})
	if b, err := c.Book(context.Background(), booking()); err != nil || b.Ref != "B1" {
		t.Fatalf("%+v, %v", b, err)
	}
}

func TestRefusedOrUnknown(t *testing.T) {
	for status, refused := range map[int]bool{400: true, 500: false, 429: false} {
		c := carrier(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"success":false,"error":"Balance is not enough","code":1}`)
		})
		_, err := c.Book(context.Background(), booking())
		var r *shipping.Refusal
		if errors.As(err, &r) != refused || err == nil {
			t.Errorf("%d: %v", status, err)
		}
	}
}

func TestTrack(t *testing.T) {
	c := carrier(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"success":true,"id":"B1","status":"delivered","courier":{"waybill_id":"W1","company":"jne","history":[
{"status":"confirmed","note":"n","updated_at":"2026-12-01T10:00:00+07:00"},{"status":"picked","note":"p","updated_at":"2026-12-01T12:00:00+07:00"}]}}`)
	})
	ev, err := c.TrackBooking(context.Background(), shipping.BookingRef{Ref: "B1"})
	if err != nil || len(ev) != 3 || ev[0].Status != shipping.StatusBooked || ev[1].Status != entity.ShipmentPickedUp ||
		ev[2].Status != shipping.StatusDelivered || ev[2].TrackingNo != "W1" {
		t.Fatalf("%+v, %v", ev, err)
	}
}

func TestNotification(t *testing.T) {
	c := carrier(t, nil)
	say := func(secret, body string) ([]shipping.Event, error) {
		n := shipping.Notification{Header: http.Header{}, Body: []byte(body)}
		n.Header.Set(DefaultWebhookHeader, secret)
		return c.ParseNotification(context.Background(), n)
	}
	ev, err := say("s3cret", `{"event":"order.status","order_id":"B1","courier_waybill_id":"W1","courier_company":"jne","status":"dropping_off"}`)
	if err != nil || len(ev) != 1 || ev[0].Ref != "B1" || ev[0].Status != entity.ShipmentOutForDelivery {
		t.Fatalf("%+v, %v", ev, err)
	}
	if ev, err := say("s3cret", ""); err != nil || len(ev) != 0 {
		t.Fatalf("ping: %+v, %v", ev, err)
	}
	if ev, err := say("s3cret", `{"event":"order.price","order_id":"B1"}`); err != nil || len(ev) != 0 {
		t.Fatalf("price: %+v, %v", ev, err)
	}
	for _, s := range []string{"", "wrong"} {
		if _, err := say(s, `{"event":"order.status","order_id":"B1","status":"delivered"}`); !errors.Is(err, shipping.ErrInvalidSignature) {
			t.Errorf("secret %q: %v", s, err)
		}
	}
}

func TestGroups(t *testing.T) {
	for in, want := range map[[4]string]string{
		{"gojek", "instant", "same_day", "parcel"}:       entity.ServiceInstant,
		{"gojek", "same_day", "same_day", "parcel"}:      entity.ServiceSameDay,
		{"jne", "yes", "overnight", "parcel"}:            entity.ServiceNextDay,
		{"jne", "reg", "standard", "parcel"}:             entity.ServiceRegular,
		{"jne", "jtr", "standard", "freight"}:            entity.ServiceCargo,
		{"lalamove", "motorcycle", "same_day", "parcel"}: entity.ServiceInstant,
		{"lalamove", "truck", "same_day", "freight"}:     entity.ServiceCargo,
		{"someone", "new", "", ""}:                       entity.ServiceRegular,
	} {
		if got := groupOf(in[0], in[1], in[2], in[3]); got != want {
			t.Errorf("%v is %s, want %s", in, got, want)
		}
	}
}

func TestPing(t *testing.T) {
	status, body := http.StatusOK, `{"success":true,"couriers":[]}`
	c := carrier(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	if err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	status, body = http.StatusUnauthorized, `{"success":false,"error":"Authorization failed","code":40101001}`
	var no interface{ KeysRefused() string }
	if err := c.Ping(context.Background()); !errors.As(err, &no) || no.KeysRefused() == "" {
		t.Fatalf("wrong key: %v", err)
	}
	status = http.StatusBadGateway
	no = nil
	if err := c.Ping(context.Background()); err == nil || errors.As(err, &no) && no.KeysRefused() != "" {
		t.Fatalf("an outage is not a refusal: %v", err)
	}
}
