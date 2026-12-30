package kiriminaja

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/shipping"
)

// server answers each path with a fixed body and keeps what was sent.
type server struct {
	answers map[string]string
	status  map[string]int
	sent    map[string]map[string]any
	calls   map[string]int
}

func carrier(t *testing.T) (*Carrier, *server) {
	t.Helper()
	c, err := New(Config{APIKey: "key-1", PIN: "123456"})
	if err != nil {
		t.Fatal(err)
	}
	s := &server{sent: map[string]map[string]any{}, calls: map[string]int{}, status: map[string]int{}, answers: map[string]string{
		"/api/mitra/v6.1/addresses": `{"status":true,"data":[
{"district_id":10,"subdistrict_id":101,"full_address":"Gegerkalong, Sukasari, Sumedang, Jawa Barat, 45366"},
{"district_id":20,"subdistrict_id":202,"full_address":"Sukarasa, Sukasari, Bandung, Jawa Barat, 40152"},
{"district_id":20,"subdistrict_id":201,"full_address":"Geger Kalong, Sukasari, Bandung, Jawa Barat, 40153"}]}`,
		"/api/mitra/v6.1/shipping_price": `{"status":true,"results":[
{"service":"jne","service_name":"JNE REG","service_type":"REG23","cost":"15000","etd":"2-3","force_insurance":false,"insurance":2500},
{"service":"sap","service_name":"SAP REG","service_type":"UDRREG","cost":12000,"etd":"3 - 4","force_insurance":true,"insurance":"2500"},
{"service":"gosend","service_type":"instant","cost":"1000"}]}`,
		"/api/mitra/v2/schedules": fmt.Sprintf(`{"status":true,"schedules":[{"clock":"2026-12-30 08:00:00","expired":1,"libur":false},
{"clock":"2026-12-31 08:00:00","expired":%[1]d,"libur":true},{"clock":"2027-01-02 09:00:00","expired":"%[1]d","libur":false}]}`, time.Now().Add(time.Hour).Unix()),
		"/api/mitra/v6.2/request_pickup": `{"status":true,"pickup_number":"P1","details":[{"order_id":"SA-1-S1","kj_order_id":"K1","awb":null}]}`,
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key-1" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		s.sent[r.URL.Path], s.calls[r.URL.Path] = b, s.calls[r.URL.Path]+1
		if k := s.status[r.URL.Path]; k != 0 {
			w.WriteHeader(k)
		}
		_, _ = io.WriteString(w, s.answers[r.URL.Path])
	}))
	t.Cleanup(srv.Close)
	c.url = srv.URL
	return c, s
}

var bandung = shipping.Location{PostalCode: "40153", RegionCode: "32.73.01.1002", Village: "Gegerkalong",
	District: "Sukasari", City: "Kota Bandung", Province: "Jawa Barat"}

func booking() shipping.BookingRequest {
	return shipping.BookingRequest{Reference: "SA-1-S1", CourierCode: "sap", ServiceCode: "UDRREG", WeightGram: 400,
		Value:     decimal.NewFromInt(100000),
		Sender:    shipping.Party{Name: "Budi", Phone: "+6281200001111", Address: "Jl. A 1", Location: bandung},
		Recipient: shipping.Party{Name: "Siti", Phone: "0813-1111-2222", Address: "Jl. B 2", Location: bandung},
		Items:     []shipping.BookingItem{{Name: "Kaos", Price: decimal.NewFromInt(50000), Quantity: 2, WeightGram: 200}}}
}

func TestRates(t *testing.T) {
	c, s := carrier(t)
	req := shipping.RateRequest{Origin: bandung, Destination: bandung, WeightGram: 400, Value: decimal.NewFromInt(100000)}
	got, err := c.Rates(context.Background(), req)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
	if !got[0].Price.Equal(decimal.NewFromInt(15000)) || got[0].CourierName != "JNE" || got[0].ServiceCode != "REG23" {
		t.Errorf("optional insurance was charged: %+v", got[0])
	}
	if !got[1].Price.Equal(decimal.NewFromInt(14500)) || got[1].Etd != "3-4" {
		t.Errorf("forced insurance is missing: %+v", got[1])
	}
	p := s.sent["/api/mitra/v6.1/shipping_price"]
	if p["origin"] != 20.0 || p["subdistrict_origin"] != 201.0 {
		t.Errorf("took another Sukasari: %v", p)
	}
	if n := s.calls["/api/mitra/v6.1/addresses"]; n != 1 {
		t.Errorf("area looked up %d times", n)
	}
}

func TestBook(t *testing.T) {
	c, s := carrier(t)
	b, err := c.Book(context.Background(), booking())
	if err != nil || b.Ref != "SA-1-S1" || b.TrackingNo != "" || !b.Price.Equal(decimal.NewFromInt(14500)) ||
		b.PickupAt == nil || b.PickupAt.UTC().Format(time.RFC3339) != "2027-01-02T02:00:00Z" {
		t.Fatalf("%+v, %v", b, err)
	}
	sent := s.sent["/api/mitra/v6.2/request_pickup"]
	p := sent["packages"].([]any)[0].(map[string]any)
	if sent["name"] != "Toko Budi" || sent["phone"] != "081200001111" || sent["pin"] != "123456" || sent["schedule"] != "2027-01-02 09:00:00" ||
		p["insurance_amount"] != 2500.0 || p["shipping_cost"] != 12000.0 || p["destination_kelurahan_id"] != 201.0 || p["qty"] != 2.0 {
		t.Fatalf("sent %v", sent)
	}
}

func TestBookRefusedOrUnknown(t *testing.T) {
	ctx := context.Background()
	const pick, track = "/api/mitra/v6.2/request_pickup", "/api/mitra/tracking"
	var no *shipping.Refusal

	c, s := carrier(t)
	s.answers[pick], s.answers[track] = `{"status":false,"text":"Saldo tidak cukup"}`, `{"status":false,"text":"not found"}`
	if _, err := c.Book(ctx, booking()); !errors.As(err, &no) || no.Reason != "Saldo tidak cukup" {
		t.Errorf("refused: %v", err)
	}
	s.answers[track] = `{"status":true,"status_code":101,"details":{"awb":"A1"}}`
	if b, err := c.Book(ctx, booking()); err != nil || b.TrackingNo != "A1" {
		t.Errorf("already booked: %+v, %v", b, err)
	}
	s.status[pick] = 502
	if _, err := c.Book(ctx, booking()); err == nil || errors.As(err, &no) {
		t.Errorf("outage: %v", err)
	}
}

func TestTrack(t *testing.T) {
	c, s := carrier(t)
	s.answers["/api/mitra/tracking"] = `{"status":true,"status_code":"200","details":{"awb":"A1","service":"jne"},"histories":[
{"created_at":"2026-12-02 10:00:00","status":"Paket diterima","status_code":200},
{"created_at":"2026-12-01 10:00:00","status":"Di gudang Bandung","status_code":"106"}]}`
	ev, err := c.TrackBooking(context.Background(), shipping.BookingRef{Reference: "SA-1-S1"})
	if err != nil || len(ev) != 2 || ev[0].Status != entity.ShipmentInTransit || ev[0].Note != "Di gudang Bandung" ||
		ev[0].At.UTC().Hour() != 3 || ev[1].Status != shipping.StatusDelivered || ev[1].TrackingNo != "A1" {
		t.Fatalf("%+v, %v", ev, err)
	}
}

func TestNotification(t *testing.T) {
	c, _ := carrier(t)
	say := func(auth, method string) ([]shipping.Event, error) {
		n := shipping.Notification{Header: http.Header{"Authorization": {auth}},
			Body: []byte(`{"method":"` + method + `","data":[{"order_id":"SA-1-S1","awb":"A1","shipped_at":"2025-01-09T07:02:03.000000Z","reason":null},{"order_id":"SA-2-S1","awb":"A2"}]}`)}
		return c.ParseNotification(context.Background(), n)
	}
	ev, err := say("Bearer key-1", "shipped_packages")
	if err != nil || len(ev) != 2 || ev[0].Reference != "SA-1-S1" || ev[0].Status != entity.ShipmentPickedUp || ev[0].At.IsZero() || !ev[1].At.IsZero() {
		t.Fatalf("%+v, %v", ev, err)
	}
	if ev, err := say("Bearer key-1", "driver_not_found"); err != nil || len(ev) != 0 {
		t.Fatalf("%+v, %v", ev, err)
	}
	if _, err := say("Bearer other", "finished_packages"); !errors.Is(err, shipping.ErrInvalidSignature) {
		t.Fatalf("forged: %v", err)
	}
}

func TestSenderName(t *testing.T) {
	for in, want := range map[string]string{"SA Store": "SA Store", "Budi": "Toko Budi", "A": "Toko Online A", "Toko Serba Ada Bandung": "Toko Serba Ada", "": "Toko Online"} {
		got := senderName(in)
		if got != want || len(got) < 8 || len(got) > 14 {
			t.Errorf("%q → %q", in, got)
		}
	}
}

func TestPlain(t *testing.T) {
	for a, b := range map[string]string{"Kota Administrasi Jakarta Selatan": "Jakarta Selatan", "Kab. Bogor": "Kabupaten Bogor", "Kota Baru": "KOTA BARU"} {
		if plain(a) != plain(b) {
			t.Errorf("%q ≠ %q", a, b)
		}
	}
}

func TestGroups(t *testing.T) {
	for in, want := range map[string]string{"same_day": entity.ServiceSameDay, "one_day": entity.ServiceNextDay,
		"trucking": entity.ServiceCargo, "economy": entity.ServiceRegular, "": entity.ServiceRegular} {
		if got := (quote{Group: in}).group(); got != want {
			t.Errorf("%q is %s, want %s", in, got, want)
		}
	}
}

func TestPing(t *testing.T) {
	c, s := carrier(t)
	const path = "/api/mitra/couriers"
	s.answers[path] = `{"status":true,"datas":[]}`
	if err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.answers[path], s.status[path] = `{"status":false,"text":"Unauthenticated"}`, http.StatusUnauthorized
	var no interface{ KeysRefused() string }
	if err := c.Ping(context.Background()); !errors.As(err, &no) || no.KeysRefused() != "Unauthenticated" {
		t.Fatalf("wrong key: %v", err)
	}
	s.status[path] = http.StatusBadGateway
	no = nil
	if err := c.Ping(context.Background()); err == nil || errors.As(err, &no) {
		t.Fatalf("an outage is not a refusal: %v", err)
	}
}
