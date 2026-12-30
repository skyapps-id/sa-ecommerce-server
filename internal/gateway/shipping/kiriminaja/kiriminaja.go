// Package kiriminaja quotes and books regular couriers through KiriminAja
// (RFC 0022 §3). Its instant couriers use other endpoints and are not offered.
package kiriminaja

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/httpjson"
	"sa-ecommerce/server/internal/ports/shipping"
)

const (
	sandboxURL    = "https://tdev.kiriminaja.com"
	productionURL = "https://client.kiriminaja.com"
)

// Fixed parts of a booking: the store records no parcel sizes, and 7 is the
// package type the documentation uses for general goods.
const (
	sideCm        = 10
	packageTypeID = 7
	platformName  = "Toko Online"
)

// Ways to pay for a pick-up.
const (
	PayCredit = "credit"
	PayCash   = "cash"
)

var (
	_ shipping.Carrier = (*Carrier)(nil)
	_ shipping.Booker  = (*Carrier)(nil)
)

var couriers = []entity.Courier{
	{Code: "jne", Name: "JNE"}, {Code: "jnt", Name: "J&T Express"}, {Code: "sicepat", Name: "SiCepat"},
	{Code: "anteraja", Name: "AnterAja"}, {Code: "ninja", Name: "Ninja Xpress"}, {Code: "idx", Name: "ID Express"},
	{Code: "lion", Name: "Lion Parcel"}, {Code: "tiki", Name: "TIKI"}, {Code: "posindonesia", Name: "Pos Indonesia"},
	{Code: "sap", Name: "SAP Express"}, {Code: "ncs", Name: "NCS"}, {Code: "rpx", Name: "RPX"},
	{Code: "paxel", Name: "Paxel"}, {Code: "jtcargo", Name: "J&T Cargo"}, {Code: "sentral", Name: "Sentral Cargo"},
}

type Config struct {
	APIKey     string
	Production bool
	// Payment is PayCredit (the KiriminAja balance) or PayCash.
	Payment string
	// PIN confirms credit payments, for accounts that set one.
	PIN string
}

type Carrier struct {
	key, payment, pin string
	url               string
	http              *http.Client
	areas             areaCache
}

func New(cfg Config) (*Carrier, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("kiriminaja needs an API key")
	}
	if cfg.Payment == "" {
		cfg.Payment = PayCredit
	}
	if cfg.Payment != PayCredit && cfg.Payment != PayCash {
		return nil, fmt.Errorf("the KiriminAja payment must be %s or %s", PayCredit, PayCash)
	}
	c := &Carrier{key: cfg.APIKey, payment: cfg.Payment, pin: cfg.PIN, url: sandboxURL, http: httpjson.NewClient(20 * time.Second)}
	if cfg.Production {
		c.url = productionURL
	}
	return c, nil
}

func (*Carrier) Name() string { return "kiriminaja" }

func (*Carrier) Couriers() []entity.Courier { return slices.Clone(couriers) }

func courierName(code string) string {
	for _, c := range couriers {
		if c.Code == code {
			return c.Name
		}
	}
	return ""
}

// num reads an amount written as a number, a string or nothing at all.
type num struct{ decimal.Decimal }

func (n *num) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		n.Decimal = decimal.Zero
		return nil
	}
	return n.Decimal.UnmarshalJSON(b)
}

type quote struct {
	Service        string `json:"service"`
	ServiceName    string `json:"service_name"`
	ServiceType    string `json:"service_type"`
	Cost           num    `json:"cost"`
	Etd            string `json:"etd"`
	ForceInsurance bool   `json:"force_insurance"`
	Insurance      num    `json:"insurance"`
	Drop           bool   `json:"drop"`
	Group          string `json:"group"`
}

func (q quote) insurance() decimal.Decimal {
	if q.ForceInsurance {
		return q.Insurance.Decimal
	}
	return decimal.Zero
}

func (q quote) group() string {
	switch q.Group {
	case "same_day":
		return entity.ServiceSameDay
	case "one_day", "next_day":
		return entity.ServiceNextDay
	case "cargo", "trucking":
		return entity.ServiceCargo
	}
	return entity.ServiceRegular // regular, economy
}

func (q quote) price() decimal.Decimal { return q.Cost.Add(q.insurance()) }

func (c *Carrier) quotes(ctx context.Context, from, to area, gram int, value decimal.Decimal, codes []string) ([]quote, error) {
	if len(codes) == 0 {
		for _, k := range couriers {
			codes = append(codes, k.Code)
		}
	}
	var a struct {
		Results []quote `json:"results"`
	}
	err := c.call(ctx, http.MethodPost, "/api/mitra/v6.1/shipping_price", map[string]any{
		"origin": from.DistrictID, "subdistrict_origin": from.SubdistrictID,
		"destination": to.DistrictID, "subdistrict_destination": to.SubdistrictID,
		"weight": max(gram, 1), "item_value": value.Round(0).IntPart(), "courier": codes,
	}, &a)
	return a.Results, err
}

func (c *Carrier) Rates(ctx context.Context, req shipping.RateRequest) ([]entity.ShippingRate, error) {
	from, err := c.area(ctx, req.Origin)
	if err != nil {
		return nil, err
	}
	to, err := c.area(ctx, req.Destination)
	if err != nil {
		return nil, err
	}
	qs, err := c.quotes(ctx, from, to, req.WeightGram, req.Value, req.Couriers)
	if err != nil {
		return nil, err
	}
	out := make([]entity.ShippingRate, 0, len(qs))
	for _, q := range qs {
		name := courierName(q.Service)
		if name == "" || q.ServiceType == "" || !q.Cost.IsPositive() {
			continue
		}
		out = append(out, entity.ShippingRate{CourierCode: q.Service, CourierName: name, ServiceCode: q.ServiceType,
			ServiceName: q.ServiceName, Price: q.price().Ceil(), Etd: strings.ReplaceAll(q.Etd, " ", ""), Group: q.group()})
	}
	return out, nil
}

func (c *Carrier) Book(ctx context.Context, req shipping.BookingRequest) (*shipping.Booking, error) {
	from, err := c.area(ctx, req.Sender.Location)
	if err != nil {
		return nil, err
	}
	to, err := c.area(ctx, req.Recipient.Location)
	if err != nil {
		return nil, err
	}
	qs, err := c.quotes(ctx, from, to, req.WeightGram, req.Value, []string{req.CourierCode})
	if err != nil {
		return nil, refusal(err)
	}
	i := slices.IndexFunc(qs, func(q quote) bool { return q.Service == req.CourierCode && q.ServiceType == req.ServiceCode })
	if i < 0 {
		return nil, &shipping.Refusal{Reason: "this courier service is not available for the parcel any more"}
	}
	q := qs[i]
	clockText, at, err := c.pickup(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]map[string]any, 0, len(req.Items))
	names, qty := []string{}, 0
	for _, it := range req.Items {
		names, qty = append(names, it.Name), qty+it.Quantity
		items = append(items, map[string]any{"name": clip(it.Name, 60), "price": it.Price.Round(0).IntPart(),
			"weight": max(it.WeightGram, 1), "width": sideCm, "height": sideCm, "length": sideCm, "qty": it.Quantity,
			"metadata": map[string]string{"sku": it.SKU}})
	}
	pack := map[string]any{
		"order_id":         req.Reference,
		"destination_name": clip(req.Recipient.Name, 40), "destination_phone": phone(req.Recipient.Phone),
		"destination_address":      address(req.Recipient),
		"destination_kecamatan_id": to.DistrictID, "destination_kelurahan_id": to.SubdistrictID,
		"destination_zipcode": req.Recipient.Location.PostalCode,
		"weight":              max(req.WeightGram, 1), "width": sideCm, "height": sideCm, "length": sideCm, "qty": max(qty, 1),
		"item_value": req.Value.Round(0).IntPart(), "shipping_cost": q.Cost.IntPart(),
		"service": q.Service, "service_type": q.ServiceType, "insurance_amount": q.insurance().Ceil().IntPart(),
		"cod": 0, "package_type_id": packageTypeID, "item_name": clip(strings.Join(names, ", "), 60),
		"drop": false, "note": clip(req.Note, 200), "items": items,
	}
	pin(pack, "destination_", req.Recipient.Location)
	body := map[string]any{
		"address": address(req.Sender), "phone": phone(req.Sender.Phone), "name": senderName(req.Sender.Name),
		"kecamatan_id": from.DistrictID, "kelurahan_id": from.SubdistrictID, "zipcode": req.Sender.Location.PostalCode,
		"payment_method": c.payment, "platform_name": platformName, "schedule": clockText,
		"packages": []any{pack},
	}
	pin(body, "", req.Sender.Location)
	if c.pin != "" {
		body["pin"] = c.pin
	}
	var a struct {
		PickupNumber string `json:"pickup_number"`
		Details      []struct {
			OrderID string `json:"order_id"`
			ID      string `json:"kj_order_id"`
			AWB     string `json:"awb"`
		} `json:"details"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/mitra/v6.2/request_pickup", body, &a); err != nil {
		var no *refused
		if !errors.As(err, &no) {
			return nil, err
		}
		// "No" may also mean the number was used by an earlier try whose answer
		// got lost: then the parcel is known.
		t, terr := c.track(ctx, req.Reference)
		if terr != nil {
			if errors.As(terr, new(*refused)) {
				return nil, &shipping.Refusal{Reason: no.text}
			}
			return nil, fmt.Errorf("kiriminaja: %s; then: %w", no.text, terr)
		}
		if t.StatusCode == "300" {
			return nil, &shipping.Refusal{Reason: no.text}
		}
		return &shipping.Booking{Ref: req.Reference, TrackingNo: t.Details.AWB, Price: q.price()}, nil
	}
	b := &shipping.Booking{Ref: req.Reference, Price: q.price(), PickupAt: at}
	for _, d := range a.Details {
		if d.OrderID == req.Reference {
			b.TrackingNo = d.AWB
		}
	}
	return b, nil
}

// wib is the zone of the times KiriminAja writes without one.
var wib = time.FixedZone("WIB", 7*3600)

const localTime = "2006-01-02 15:04:05"

// pickup is the first slot a courier still comes in.
func (c *Carrier) pickup(ctx context.Context) (string, *time.Time, error) {
	var a struct {
		Schedules []struct {
			Clock   string `json:"clock"`
			Expired num    `json:"expired"`
			Holiday bool   `json:"libur"`
		} `json:"schedules"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/mitra/v2/schedules", map[string]any{}, &a); err != nil {
		return "", nil, refusal(err)
	}
	now := clock.Now().Unix()
	for _, s := range a.Schedules {
		if s.Holiday || s.Expired.IsPositive() && s.Expired.IntPart() <= now {
			continue
		}
		if at, err := time.ParseInLocation(localTime, s.Clock, wib); err == nil {
			return s.Clock, &at, nil
		}
	}
	return "", nil, &shipping.Refusal{Reason: "no pick-up schedule is open right now"}
}

func (c *Carrier) CancelBooking(ctx context.Context, b shipping.BookingRef, reason string) error {
	if b.TrackingNo == "" {
		return &shipping.Refusal{Reason: "KiriminAja cancels by tracking number, and has not given one yet"}
	}
	reason = clip(reason, 200)
	if len([]rune(reason)) < 5 {
		reason = "Dibatalkan toko: " + reason
	}
	return refusal(c.call(ctx, http.MethodPost, "/api/mitra/v3/cancel_shipment", map[string]any{"awb": b.TrackingNo, "reason": reason}, nil))
}

type tracking struct {
	StatusCode string
	Details    struct {
		AWB     string `json:"awb"`
		Service string `json:"service"`
	}
	Histories []struct {
		At     string `json:"created_at"`
		Status string `json:"status"`
		Code   code   `json:"status_code"`
	}
}

// code is a status written as a number or a string.
type code string

func (k *code) UnmarshalJSON(b []byte) error {
	*k = code(strings.Trim(string(b), `"`))
	return nil
}

func (c *Carrier) track(ctx context.Context, reference string) (*tracking, error) {
	var a struct {
		Code code `json:"status_code"`
		tracking
	}
	if err := c.call(ctx, http.MethodPost, "/api/mitra/tracking", map[string]any{"order_id": reference}, &a); err != nil {
		return nil, err
	}
	a.StatusCode = string(a.Code)
	return &a.tracking, nil
}

func (c *Carrier) TrackBooking(ctx context.Context, b shipping.BookingRef) ([]shipping.Event, error) {
	t, err := c.track(ctx, b.Reference)
	if err != nil {
		return nil, err
	}
	ev := func(status, note string, at time.Time) shipping.Event {
		return shipping.Event{Reference: b.Reference, CourierCode: t.Details.Service, TrackingNo: t.Details.AWB,
			Status: status, Note: note, At: at}
	}
	out := make([]shipping.Event, 0, len(t.Histories)+1)
	for _, h := range t.Histories {
		at, _ := time.ParseInLocation(localTime, h.At, wib)
		out = append(out, ev(statusOf(string(h.Code)), h.Status, at))
	}
	slices.SortStableFunc(out, func(a, b shipping.Event) int { return a.At.Compare(b.At) })
	if s := statusOf(t.StatusCode); len(out) == 0 || out[len(out)-1].Status != s {
		out = append(out, ev(s, "", time.Time{}))
	}
	return out, nil
}

func statusOf(code string) string {
	switch code {
	case "100", "101", "102", "104", "105", "110":
		return shipping.StatusBooked
	case "103":
		return entity.ShipmentPickedUp
	case "106":
		return entity.ShipmentInTransit
	case "107", "152":
		return entity.ShipmentDeliveryFailed
	case "200":
		return shipping.StatusDelivered
	case "300":
		return shipping.StatusCancelled
	case "400", "401", "402", "403", "404", "405", "406":
		return shipping.StatusReturned
	}
	return shipping.StatusOther
}

// ParseNotification: KiriminAja sends the store's own API key back.
func (c *Carrier) ParseNotification(_ context.Context, n shipping.Notification) ([]shipping.Event, error) {
	if subtle.ConstantTimeCompare([]byte(n.Header.Get("Authorization")), []byte("Bearer "+c.key)) != 1 {
		return nil, shipping.ErrInvalidSignature
	}
	var b struct {
		Method string `json:"method"`
		Data   []struct {
			OrderID    string  `json:"order_id"`
			AWB        string  `json:"awb"`
			ShippedAt  *string `json:"shipped_at"`
			FinishedAt *string `json:"finished_at"`
			ReturnedAt *string `json:"returned_at"`
			Reason     string  `json:"reason"`
		} `json:"data"`
	}
	if err := json.Unmarshal(n.Body, &b); err != nil {
		return nil, fmt.Errorf("kiriminaja notification: %w", err)
	}
	status := ""
	switch b.Method {
	case "processed_packages":
		status = shipping.StatusBooked
	case "shipped_packages":
		status = entity.ShipmentPickedUp
	case "finished_packages":
		status = shipping.StatusDelivered
	case "canceled_packages":
		status = shipping.StatusCancelled
	case "problem_packages":
		status = entity.ShipmentDeliveryFailed
	case "returned_packages", "return_finished_packages":
		status = shipping.StatusReturned
	default:
		return nil, nil
	}
	out := make([]shipping.Event, 0, len(b.Data))
	for _, d := range b.Data {
		if d.OrderID == "" {
			return nil, fmt.Errorf("kiriminaja notification without an order id")
		}
		ev := shipping.Event{Reference: d.OrderID, TrackingNo: d.AWB, Status: status, Note: d.Reason}
		var at *string
		switch status {
		case entity.ShipmentPickedUp:
			at = d.ShippedAt
		case shipping.StatusDelivered:
			at = d.FinishedAt
		case shipping.StatusReturned:
			at = d.ReturnedAt
		}
		if at != nil {
			ev.At, _ = time.Parse(time.RFC3339, *at)
		}
		out = append(out, ev)
	}
	return out, nil
}

// refused is a clear "no" from KiriminAja.
type refused struct {
	status int
	text   string
}

// Ping asks for the courier list, which only a valid key gets.
func (c *Carrier) Ping(ctx context.Context) error {
	return c.call(ctx, http.MethodPost, "/api/mitra/couriers", map[string]any{}, nil)
}

func (r *refused) KeysRefused() string { return r.text }

func (r *refused) Error() string { return fmt.Sprintf("kiriminaja %d: %s", r.status, r.text) }

func refusal(err error) error {
	var no *refused
	if errors.As(err, &no) {
		return &shipping.Refusal{Reason: no.text}
	}
	return err
}

func (c *Carrier) call(ctx context.Context, method, path string, body, dst any) error {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
	}
	status, answer, err := httpjson.Do(ctx, c.http, method, c.url+path, http.Header{"Authorization": {"Bearer " + c.key}}, raw)
	if err != nil {
		return fmt.Errorf("kiriminaja: %w", err)
	}
	var head struct {
		OK   *bool  `json:"status"`
		Text string `json:"text"`
	}
	err = json.Unmarshal(answer, &head)
	switch {
	case status == http.StatusTooManyRequests || status >= 500 || err != nil || head.OK == nil && status < 300:
		// Nothing certain: a limit, an outage or an answer nobody understands.
		return fmt.Errorf("kiriminaja %d: %s", status, clip(head.Text, 200))
	case status >= 300 || !*head.OK:
		if head.Text == "" {
			head.Text = "no reason given"
		}
		return &refused{status: status, text: clip(head.Text, 300)}
	}
	if dst == nil {
		return nil
	}
	if err := json.Unmarshal(answer, dst); err != nil {
		return fmt.Errorf("kiriminaja: unexpected answer: %w", err)
	}
	return nil
}

// Shapes KiriminAja insists on.

func pin(body map[string]any, prefix string, l shipping.Location) {
	if l.Latitude != nil && l.Longitude != nil {
		body[prefix+"latitude"], body[prefix+"longitude"] = *l.Latitude, *l.Longitude
	}
}

// address is 20 to 250 characters, with the area names so a driver can read it.
func address(p shipping.Party) string {
	l := p.Location
	parts := []string{}
	for _, s := range []string{p.Address, p.Note, l.Village, l.District, l.City, l.Province} {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	return clip(strings.Join(parts, ", "), 250)
}

// senderName is 8 to 14 characters.
func senderName(s string) string {
	s = strings.TrimSpace(s)
	for _, prefix := range []string{"", "Toko ", "Toko Online "} {
		if n := prefix + s; len([]rune(n)) >= 8 {
			return strings.TrimSpace(clip(n, 14))
		}
	}
	return "Toko Online"
}

// phone is 08…, digits only.
func phone(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if strings.HasPrefix(s, "62") {
		s = "0" + s[2:]
	}
	return s
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// area is a village in KiriminAja's own numbering.
type area struct {
	DistrictID    int
	SubdistrictID int
}

// area finds the village by name: KiriminAja has its own ids and no official codes.
func (c *Carrier) area(ctx context.Context, l shipping.Location) (area, error) {
	key := l.RegionCode
	if a, ok := c.areas.get(key); ok {
		return a, nil
	}
	if l.District == "" || l.City == "" {
		return area{}, fmt.Errorf("kiriminaja: no district and city for region %q", l.RegionCode)
	}
	for _, q := range []string{l.Village, l.District} {
		if q == "" {
			continue
		}
		var a struct {
			Data []found `json:"data"`
		}
		err := c.call(ctx, http.MethodGet, "/api/mitra/v6.1/addresses?search="+url.QueryEscape(q), nil, &a)
		if errors.As(err, new(*refused)) {
			continue
		}
		if err != nil {
			return area{}, err
		}
		if best, ok := match(a.Data, l); ok {
			c.areas.put(key, best)
			return best, nil
		}
	}
	return area{}, fmt.Errorf("kiriminaja: %s, %s, %s not found among its areas", l.Village, l.District, l.City)
}

type found struct {
	District    int    `json:"district_id"`
	Subdistrict int    `json:"subdistrict_id"`
	Full        string `json:"full_address"`
}

// match wants the same district and city. Within it the same village is best,
// then the same postal code; any other village of the district still gets the
// parcel to the right sorting office.
func match(list []found, l shipping.Location) (area, bool) {
	best, score := area{}, 0
	for _, a := range list {
		p := strings.Split(a.Full, ",")
		if len(p) < 4 || a.District == 0 || a.Subdistrict == 0 {
			continue
		}
		if plain(p[1]) != plain(l.District) || plain(p[2]) != plain(l.City) {
			continue
		}
		s := 1
		if plain(p[0]) == plain(l.Village) {
			s += 2
		}
		if l.PostalCode != "" && strings.TrimSpace(p[len(p)-1]) == l.PostalCode {
			s++
		}
		if s > score {
			best, score = area{a.District, a.Subdistrict}, s
		}
	}
	return best, score > 0
}

// plain compares names written differently: "Kota Administrasi Jakarta
// Selatan" and "Jakarta Selatan", "Gegerkalong" and "Geger Kalong".
func plain(s string) string {
	w := strings.Fields(strings.ToLower(strings.ReplaceAll(s, ".", " ")))
	for len(w) > 1 && slices.Contains([]string{"kota", "kabupaten", "kab", "administrasi", "adm", "kecamatan", "kec", "kelurahan", "kel", "desa"}, w[0]) {
		w = w[1:]
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, strings.Join(w, ""))
}
