// Package sandbox is a made-up courier provider for development and tests:
// fixed couriers, prices by zone and weight, no network. Its simulator on this
// server (/v1/sandbox/shipments) plays the courier and answers with a signed
// callback through the same webhook path as a real provider.
package sandbox

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/shipping"
)

var (
	_ shipping.Carrier = (*Carrier)(nil)
	_ shipping.Booker  = (*Carrier)(nil)
)

// SignatureHeader carries hex(HMAC-SHA256(secret, body)).
const SignatureHeader = "X-Sandbox-Signature"

type Carrier struct {
	secret  []byte
	pageURL string
}

// New signs callbacks with secret; an empty secret gets a random one, which
// is enough because the simulator and the webhook run in the same process.
func New(secret, apiBaseURL string) *Carrier {
	key := []byte(secret)
	if len(key) == 0 {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
	}
	return &Carrier{secret: key, pageURL: strings.TrimRight(apiBaseURL, "/") + "/v1/sandbox/shipments"}
}

// SimulatorURL opens the simulator on one parcel.
func (c *Carrier) SimulatorURL(trackingNo string) string {
	return c.pageURL + "?tracking_no=" + url.QueryEscape(trackingNo)
}

// Body is the sandbox callback payload.
type Body struct {
	// Ref names a booked parcel.
	Ref         string `json:"ref,omitempty"`
	CourierCode string `json:"courier_code"`
	TrackingNo  string `json:"tracking_no"`
	Status      string `json:"status"`
	Location    string `json:"location,omitempty"`
	Note        string `json:"note,omitempty"`
	// At is when it happened, RFC 3339.
	At time.Time `json:"at,omitzero"`
}

// Notify builds a signed callback, as the simulator sends it.
func (c *Carrier) Notify(b Body) (shipping.Notification, error) {
	raw, err := json.Marshal(b)
	if err != nil {
		return shipping.Notification{}, err
	}
	n := shipping.Notification{Header: http.Header{}, Body: raw}
	n.Header.Set(SignatureHeader, hex.EncodeToString(c.sign(raw)))
	return n, nil
}

func (c *Carrier) ParseNotification(_ context.Context, n shipping.Notification) ([]shipping.Event, error) {
	got, err := hex.DecodeString(n.Header.Get(SignatureHeader))
	if err != nil || !hmac.Equal(got, c.sign(n.Body)) {
		return nil, shipping.ErrInvalidSignature
	}
	var b Body
	if err := json.Unmarshal(n.Body, &b); err != nil {
		return nil, fmt.Errorf("sandbox notification: %w", err)
	}
	if b.TrackingNo == "" {
		return nil, fmt.Errorf("sandbox notification without a tracking number")
	}
	status := shipping.StatusOther
	switch b.Status {
	case shipping.StatusDelivered, shipping.StatusCancelled, shipping.StatusReturned:
		status = b.Status
	default:
		if entity.ValidShipmentStep(b.Status) {
			status = b.Status
		}
	}
	return []shipping.Event{{Ref: b.Ref, CourierCode: b.CourierCode, TrackingNo: b.TrackingNo, Status: status,
		Location: b.Location, Note: b.Note, At: b.At}}, nil
}

func (c *Carrier) sign(body []byte) []byte {
	m := hmac.New(sha256.New, c.secret)
	m.Write(body)
	return m.Sum(nil)
}

func (*Carrier) Name() string { return "sandbox" }

// Book accepts every parcel. Its numbers follow from the reference, so asking
// twice gives the same booking.
func (c *Carrier) Book(ctx context.Context, req shipping.BookingRequest) (*shipping.Booking, error) {
	rates, err := c.Rates(ctx, shipping.RateRequest{Origin: req.Sender.Location, Destination: req.Recipient.Location,
		WeightGram: req.WeightGram, Value: req.Value})
	if err != nil {
		return nil, err
	}
	for _, r := range rates {
		if r.CourierCode == req.CourierCode && r.ServiceCode == req.ServiceCode {
			h := sha256.Sum256([]byte(req.Reference))
			id := strings.ToUpper(hex.EncodeToString(h[:6]))
			return &shipping.Booking{Ref: "SBX-" + id, TrackingNo: "SBX" + id, Price: r.Price}, nil
		}
	}
	return nil, &shipping.Refusal{Reason: "unknown sandbox service"}
}

func (*Carrier) CancelBooking(context.Context, shipping.BookingRef, string) error { return nil }

// TrackBooking knows nothing: the simulator reports every step by callback.
func (*Carrier) TrackBooking(context.Context, shipping.BookingRef) ([]shipping.Event, error) {
	return nil, nil
}

// Fictional couriers, so nobody mistakes a sandbox quote for a real one.
var couriers = []entity.Courier{
	{Code: "kilat", Name: "Kilat Express (sandbox)"},
	{Code: "sigap", Name: "Sigap Kurir (sandbox)"},
	{Code: "hemat", Name: "Hemat Kargo (sandbox)"},
}

func (*Carrier) Couriers() []entity.Courier { return append([]entity.Courier{}, couriers...) }

type service struct {
	courier, code, name, group string
	// perKg by zone: same province, same island, elsewhere.
	perKg [3]int64
	etd   [3]string
	// minKg is the least weight charged.
	minKg int
}

var services = []service{
	{"kilat", "REG", "Reguler", entity.ServiceRegular, [3]int64{9000, 16000, 34000}, [3]string{"1-2", "2-3", "3-6"}, 1},
	{"kilat", "YES", "Yakin Esok Sampai", entity.ServiceNextDay, [3]int64{15000, 26000, 52000}, [3]string{"1", "1", "1-2"}, 1},
	{"sigap", "STD", "Standar", entity.ServiceRegular, [3]int64{8000, 15000, 31000}, [3]string{"2-3", "2-4", "4-7"}, 1},
	{"hemat", "CARGO", "Kargo", entity.ServiceCargo, [3]int64{25000, 35000, 60000}, [3]string{"2-4", "3-6", "5-10"}, 5},
	// Within the province only.
	{"sigap", "SDS", "Same Day", entity.ServiceSameDay, [3]int64{22000}, [3]string{"6-8 jam"}, 1},
	{"kilat", "INST", "Instan", entity.ServiceInstant, [3]int64{40000}, [3]string{"1-3 jam"}, 1},
}

func (c *Carrier) Rates(_ context.Context, req shipping.RateRequest) ([]entity.ShippingRate, error) {
	z := zone(req.Origin, req.Destination)
	kg := max((req.WeightGram+999)/1000, 1)
	names := map[string]string{}
	for _, c := range couriers {
		names[c.Code] = c.Name
	}
	out := make([]entity.ShippingRate, 0, len(services))
	for _, s := range services {
		if s.perKg[z] == 0 {
			continue
		}
		out = append(out, entity.ShippingRate{
			CourierCode: s.courier,
			CourierName: names[s.courier],
			ServiceCode: s.code,
			ServiceName: s.name,
			Price:       decimal.NewFromInt(s.perKg[z] * int64(max(kg, s.minKg))),
			Etd:         s.etd[z],
			Group:       s.group,
		})
	}
	return out, nil
}

// zone is 0 within a province, 1 on the same island group, 2 otherwise. It
// reads the province from the village code, or else the postal code's first digit.
func zone(from, to shipping.Location) int {
	a, b := province(from), province(to)
	if a == "" || b == "" {
		return 2
	}
	if a == b {
		return 0
	}
	if a[0] == b[0] {
		return 1
	}
	return 2
}

func province(l shipping.Location) string {
	if len(l.RegionCode) >= 2 {
		return l.RegionCode[:2]
	}
	if p := strings.TrimSpace(l.PostalCode); len(p) >= 2 {
		// Postal codes group by region too; "P" keeps them apart from province codes.
		return "P" + p[:1]
	}
	return ""
}
