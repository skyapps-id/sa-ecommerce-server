// Package biteship quotes and books couriers through Biteship (RFC 0022 §3).
package biteship

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/httpjson"
	"sa-ecommerce/server/internal/ports/shipping"
)

const baseURL = "https://api.biteship.com"

// DefaultWebhookHeader carries the webhook secret; the dashboard lets the
// store name it ("signature key").
const DefaultWebhookHeader = "X-Webhook-Secret"

// codeReferenceUsed: this reference already has an order, named in the details.
const codeReferenceUsed = 40002060

var (
	_ shipping.Carrier = (*Carrier)(nil)
	_ shipping.Booker  = (*Carrier)(nil)
)

var couriers = []entity.Courier{
	{Code: "jne", Name: "JNE"}, {Code: "jnt", Name: "J&T Express"}, {Code: "sicepat", Name: "SiCepat"},
	{Code: "anteraja", Name: "AnterAja"}, {Code: "ninja", Name: "Ninja Xpress"}, {Code: "idexpress", Name: "ID Express"},
	{Code: "lion", Name: "Lion Parcel"}, {Code: "tiki", Name: "TIKI"}, {Code: "pos", Name: "Pos Indonesia"},
	{Code: "sap", Name: "SAP Express"}, {Code: "wahana", Name: "Wahana"}, {Code: "rpx", Name: "RPX"},
	{Code: "jdl", Name: "JDL Express"}, {Code: "paxel", Name: "Paxel"}, {Code: "jntcargo", Name: "J&T Cargo"},
	{Code: "sentralcargo", Name: "Sentral Cargo"}, {Code: "dash_express", Name: "Dash Express"}, {Code: "rara", Name: "Rara Delivery"},
	{Code: "gojek", Name: "GoSend"}, {Code: "grab", Name: "GrabExpress"}, {Code: "borzo", Name: "Borzo"},
	{Code: "lalamove", Name: "Lalamove"}, {Code: "deliveree", Name: "Deliveree"},
}

type Config struct {
	APIKey string
	// WebhookSecret comes back in WebhookHeader with every callback.
	WebhookSecret string
	WebhookHeader string
	// DropOff: the store brings parcels to the agent instead of having them collected.
	DropOff bool
}

type Carrier struct {
	key, secret, header string
	collection          string
	url                 string
	http                *http.Client
}

func New(cfg Config) (*Carrier, error) {
	if cfg.APIKey == "" || cfg.WebhookSecret == "" {
		return nil, fmt.Errorf("biteship needs an API key and a webhook secret")
	}
	c := &Carrier{key: cfg.APIKey, secret: cfg.WebhookSecret, header: cfg.WebhookHeader, collection: "pickup",
		url: baseURL, http: httpjson.NewClient(20 * time.Second)}
	if c.header == "" {
		c.header = DefaultWebhookHeader
	}
	if cfg.DropOff {
		c.collection = "drop_off"
	}
	return c, nil
}

func (*Carrier) Name() string { return "biteship" }

func (*Carrier) Couriers() []entity.Courier { return slices.Clone(couriers) }

type item struct {
	Name     string          `json:"name"`
	SKU      string          `json:"sku,omitempty"`
	Value    decimalAsNumber `json:"value"`
	Quantity int             `json:"quantity"`
	Weight   int             `json:"weight"`
}

// decimalAsNumber: whole rupiah as a JSON number, not a string.
type decimalAsNumber struct{ decimal.Decimal }

func (d decimalAsNumber) MarshalJSON() ([]byte, error) { return []byte(d.Round(0).String()), nil }

func (c *Carrier) Rates(ctx context.Context, req shipping.RateRequest) ([]entity.ShippingRate, error) {
	codes := req.Couriers
	if len(codes) == 0 {
		for _, k := range couriers {
			codes = append(codes, k.Code)
		}
	}
	body := map[string]any{
		"couriers": strings.Join(codes, ","),
		"items": []item{{Name: "Pesanan", Value: decimalAsNumber{req.Value}, Quantity: 1,
			Weight: max(req.WeightGram, 1)}},
	}
	if err := place(body, "origin", req.Origin); err != nil {
		return nil, err
	}
	if err := place(body, "destination", req.Destination); err != nil {
		return nil, err
	}
	var a struct {
		Pricing []struct {
			Courier     string          `json:"courier_code"`
			CourierName string          `json:"courier_name"`
			Service     string          `json:"courier_service_code"`
			ServiceName string          `json:"courier_service_name"`
			Price       decimal.Decimal `json:"price"`
			Range       string          `json:"shipment_duration_range"`
			Unit        string          `json:"shipment_duration_unit"`
			Collection  []string        `json:"available_collection_method"`
			ServiceType string          `json:"service_type"`
			ShipType    string          `json:"shipping_type"`
		} `json:"pricing"`
	}
	if err := c.call(ctx, http.MethodPost, "/v1/rates/couriers", body, &a); err != nil {
		return nil, err
	}
	out := make([]entity.ShippingRate, 0, len(a.Pricing))
	for _, p := range a.Pricing {
		if p.Courier == "" || p.Service == "" || p.Price.IsNegative() ||
			len(p.Collection) > 0 && !slices.Contains(p.Collection, c.collection) {
			continue
		}
		etd := strings.ReplaceAll(p.Range, " ", "")
		if etd != "" && p.Unit == "hours" {
			etd += " jam"
		}
		out = append(out, entity.ShippingRate{CourierCode: p.Courier, CourierName: p.CourierName,
			ServiceCode: p.Service, ServiceName: p.ServiceName, Price: p.Price.Ceil(), Etd: etd,
			Group: groupOf(p.Courier, p.Service, p.ServiceType, p.ShipType)})
	}
	return out, nil
}

// cargoServices are heavy-goods services Biteship files under "standard".
var cargoServices = map[string]bool{"jne/jtr": true, "lion/big_pack": true, "sicepat/gokil": true, "idexpress/idtruck": true,
	"rpx/hwp": true, "rpx/ecp": true, "sap/cargo": true, "pos/jumbo_ekonomi": true, "paxel/paxel_big": true}

// groupOf sorts a service. Biteship calls instant deliveries "same_day" too,
// so those are told apart by courier and service.
func groupOf(courier, service, serviceType, shippingType string) string {
	switch {
	case courier == "jntcargo" || courier == "sentralcargo" || courier == "deliveree" ||
		courier == "lalamove" && service != "motorcycle" && service != "mpv" || cargoServices[courier+"/"+service]:
		return entity.ServiceCargo
	case strings.HasPrefix(service, "instant") || courier == "lalamove" || courier == "borzo":
		return entity.ServiceInstant
	case serviceType == "same_day":
		return entity.ServiceSameDay
	case serviceType == "overnight" || serviceType == "next_day":
		return entity.ServiceNextDay
	case shippingType == "freight":
		return entity.ServiceCargo
	}
	return entity.ServiceRegular
}

// Ping asks for the courier list, which only a valid key gets.
func (c *Carrier) Ping(ctx context.Context) error {
	var a struct{}
	return c.call(ctx, http.MethodGet, "/v1/couriers", nil, &a)
}

// place writes one end of a quote: regular couriers go by postal code, instant
// ones by coordinates.
func place(body map[string]any, end string, l shipping.Location) error {
	post, err := strconv.Atoi(l.PostalCode)
	if err != nil {
		return fmt.Errorf("biteship: %s postal code %q", end, l.PostalCode)
	}
	body[end+"_postal_code"] = post
	if l.Latitude != nil && l.Longitude != nil {
		body[end+"_latitude"], body[end+"_longitude"] = *l.Latitude, *l.Longitude
	}
	return nil
}

type order struct {
	ID      string          `json:"id"`
	Status  string          `json:"status"`
	Price   decimal.Decimal `json:"price"`
	Courier struct {
		WaybillID string `json:"waybill_id"`
		Link      string `json:"link"`
		Company   string `json:"company"`
		History   []struct {
			Status string    `json:"status"`
			Note   string    `json:"note"`
			At     time.Time `json:"updated_at"`
		} `json:"history"`
	} `json:"courier"`
}

func (o *order) booking() *shipping.Booking {
	return &shipping.Booking{Ref: o.ID, TrackingNo: o.Courier.WaybillID, Price: o.Price, TrackURL: link(o.Courier.Link)}
}

func (c *Carrier) Book(ctx context.Context, req shipping.BookingRequest) (*shipping.Booking, error) {
	items := make([]item, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, item{Name: clip(it.Name, 100), SKU: it.SKU, Value: decimalAsNumber{it.Price},
			Quantity: it.Quantity, Weight: max(it.WeightGram, 1)})
	}
	body := map[string]any{
		"shipper_contact_name": req.Sender.Name, "shipper_contact_phone": req.Sender.Phone,
		"shipper_organization": req.Sender.Name,
		"courier_company":      req.CourierCode, "courier_type": req.ServiceCode,
		"origin_collection_method": c.collection,
		"delivery_type":            "now", "order_note": req.Note, "reference_id": req.Reference, "items": items,
	}
	if err := party(body, "origin", req.Sender); err != nil {
		return nil, err
	}
	if err := party(body, "destination", req.Recipient); err != nil {
		return nil, err
	}
	var o order
	err := c.call(ctx, http.MethodPost, "/v1/orders", body, &o)
	if p, ok := err.(*problem); ok && p.Code == codeReferenceUsed && p.Details.OrderID != "" {
		// Asked before without hearing the answer: it is booked.
		o = order{}
		if err := c.call(ctx, http.MethodGet, "/v1/orders/"+url.PathEscape(p.Details.OrderID), nil, &o); err != nil {
			return nil, fmt.Errorf("biteship: read booked order: %w", err)
		}
		return o.booking(), nil
	}
	if err != nil {
		return nil, refusal(err)
	}
	if o.ID == "" {
		return nil, fmt.Errorf("biteship: no order id in the answer")
	}
	return o.booking(), nil
}

func party(body map[string]any, end string, p shipping.Party) error {
	post, err := strconv.Atoi(p.Location.PostalCode)
	if err != nil {
		return &shipping.Refusal{Reason: end + " has no postal code"}
	}
	body[end+"_contact_name"], body[end+"_contact_phone"] = p.Name, p.Phone
	if p.Email != "" {
		body[end+"_contact_email"] = p.Email
	}
	l := p.Location
	body[end+"_address"] = join(p.Address, l.Village, l.District, l.City, l.Province, l.PostalCode)
	body[end+"_note"] = p.Note
	body[end+"_postal_code"] = post
	if l.Latitude != nil && l.Longitude != nil {
		body[end+"_coordinate"] = map[string]float64{"latitude": *l.Latitude, "longitude": *l.Longitude}
	}
	return nil
}

func (c *Carrier) CancelBooking(ctx context.Context, b shipping.BookingRef, reason string) error {
	var a struct{}
	return refusal(c.call(ctx, http.MethodPost, "/v1/orders/"+url.PathEscape(b.Ref)+"/cancel",
		map[string]any{"cancellation_reason_code": "others", "cancellation_reason": reason}, &a))
}

func (c *Carrier) TrackBooking(ctx context.Context, b shipping.BookingRef) ([]shipping.Event, error) {
	var o order
	if err := c.call(ctx, http.MethodGet, "/v1/orders/"+url.PathEscape(b.Ref), nil, &o); err != nil {
		return nil, err
	}
	ev := func(status, note string, at time.Time) shipping.Event {
		return shipping.Event{Ref: b.Ref, CourierCode: o.Courier.Company, TrackingNo: o.Courier.WaybillID,
			Status: statusOf(status), Note: note, At: at}
	}
	out := make([]shipping.Event, 0, len(o.Courier.History)+1)
	last := ""
	for _, h := range o.Courier.History {
		out = append(out, ev(h.Status, h.Note, h.At))
		last = statusOf(h.Status)
	}
	slices.SortStableFunc(out, func(a, b shipping.Event) int { return a.At.Compare(b.At) })
	if statusOf(o.Status) != last {
		out = append(out, ev(o.Status, "", time.Time{}))
	}
	return out, nil
}

func statusOf(s string) string {
	switch s {
	case "confirmed", "scheduled", "allocated", "picking_up":
		return shipping.StatusBooked
	case "picked":
		return entity.ShipmentPickedUp
	case "in_transit":
		return entity.ShipmentInTransit
	case "dropping_off":
		return entity.ShipmentOutForDelivery
	case "delivered":
		return shipping.StatusDelivered
	case "cancelled", "rejected", "courier_not_found":
		return shipping.StatusCancelled
	case "return_in_transit", "returned", "disposed":
		return shipping.StatusReturned
	}
	// on_hold, and whatever Biteship adds.
	return shipping.StatusOther
}

// ParseNotification: Biteship does not sign the body, it repeats a secret the
// store chose. The empty call it makes while a webhook is being added carries
// the secret too.
func (c *Carrier) ParseNotification(_ context.Context, n shipping.Notification) ([]shipping.Event, error) {
	if subtle.ConstantTimeCompare([]byte(n.Header.Get(c.header)), []byte(c.secret)) != 1 {
		return nil, shipping.ErrInvalidSignature
	}
	if len(strings.TrimSpace(string(n.Body))) == 0 {
		return nil, nil
	}
	var b struct {
		Event   string `json:"event"`
		OrderID string `json:"order_id"`
		Status  string `json:"status"`
		Courier string `json:"courier_company"`
		Waybill string `json:"courier_waybill_id"`
	}
	if err := json.Unmarshal(n.Body, &b); err != nil {
		return nil, fmt.Errorf("biteship notification: %w", err)
	}
	ev := shipping.Event{Ref: b.OrderID, CourierCode: b.Courier, TrackingNo: b.Waybill}
	switch b.Event {
	case "order.status":
		ev.Status = statusOf(b.Status)
	case "order.waybill_id":
		ev.Status = shipping.StatusBooked
	default:
		return nil, nil
	}
	if ev.Ref == "" {
		return nil, fmt.Errorf("biteship notification without an order id")
	}
	return []shipping.Event{ev}, nil
}

// problem is an answer that says no.
type problem struct {
	Status  int
	Reason  string `json:"error"`
	Code    int    `json:"code"`
	Details struct {
		OrderID string `json:"order_id"`
	} `json:"details"`
}

func (p *problem) Error() string {
	return fmt.Sprintf("biteship %d (%d): %s", p.Status, p.Code, p.Reason)
}

// KeysRefused is Biteship's reason; empty when it may be an outage.
func (p *problem) KeysRefused() string {
	if p.Status >= 500 {
		return ""
	}
	return p.Reason
}

// refusal keeps "no" apart from "do not know": a refused request made nothing,
// a broken connection or server may have.
func refusal(err error) error {
	if p, ok := err.(*problem); ok && p.Status < 500 && p.Status != http.StatusTooManyRequests {
		return &shipping.Refusal{Reason: p.Reason}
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
	status, answer, err := httpjson.Do(ctx, c.http, method, c.url+path, http.Header{"Authorization": {c.key}}, raw)
	if err != nil {
		return fmt.Errorf("biteship: %w", err)
	}
	var ok struct {
		Success *bool `json:"success"`
	}
	if err := json.Unmarshal(answer, &ok); err != nil {
		return fmt.Errorf("biteship %d: unreadable answer", status)
	}
	if status >= 300 || ok.Success == nil || !*ok.Success {
		p := &problem{}
		_ = json.Unmarshal(answer, p)
		p.Status = status
		if p.Reason == "" {
			p.Reason = "no reason given"
		}
		return p
	}
	if err := json.Unmarshal(answer, dst); err != nil {
		return fmt.Errorf("biteship: unexpected answer: %w", err)
	}
	return nil
}

func join(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return strings.TrimSpace(s) == "" }), ", ")
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// link is shown to people: only a web page will do.
func link(s string) string {
	if u, err := url.Parse(s); err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return s
}
