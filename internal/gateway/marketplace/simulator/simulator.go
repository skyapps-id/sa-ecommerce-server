// Package simulator is a small Shopee for development (RFC 0031): it answers
// the calls the store makes, checks their signatures and sends the same
// messages, so the whole flow can be tried without an account. Its products
// are the store's own.
package simulator

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/marketplace/shopee"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
)

const (
	PartnerID  = 1000001
	PartnerKey = "simulator-partner-key"
	PushKey    = "simulator-push-key"
	ShopID     = 700001

	// Path is where it is mounted.
	Path = "/v1/sandbox/shopee"

	settingsKey = "marketplace:simulator"
	tokenTTL    = 4 * time.Hour
)

// Store keeps its state over restarts.
type Store interface {
	Get(ctx context.Context, key string, dst any) (bool, error)
	Put(ctx context.Context, key string, value any) error
}

// Catalog gives the store's products.
type Catalog func(ctx context.Context) ([]entity.MarketplaceSample, error)

type Model struct {
	ID        int64  `json:"id"`
	VariantID string `json:"variant_id"`
	Name      string `json:"name"`
	SKU       string `json:"sku"`
	Price     int64  `json:"price"`
	Stock     int    `json:"stock"`
	// Tier is which option of each tier it is.
	Tier   []int `json:"tier"`
	Weight int   `json:"weight"`
}

type Item struct {
	ID        int64   `json:"id"`
	ProductID string  `json:"product_id"`
	Name      string  `json:"name"`
	Image     string  `json:"image"`
	Models    []Model `json:"models"`
	// Those the catalog does not fill in.
	Text     string   `json:"text"`
	Images   []string `json:"images"`
	Tiers    []Tier   `json:"tiers"`
	Weight   int      `json:"weight"`
	Unlisted bool     `json:"unlisted"`
}

type Line struct {
	ItemID  int64  `json:"item_id"`
	ModelID int64  `json:"model_id"`
	Name    string `json:"name"`
	Variant string `json:"variant"`
	SKU     string `json:"sku"`
	Qty     int    `json:"qty"`
	Price   int64  `json:"price"`
	Paid    int64  `json:"paid"`
}

type Order struct {
	Number    string `json:"number"`
	Status    string `json:"status"`
	Buyer     string `json:"buyer"`
	Lines     []Line `json:"lines"`
	Created   int64  `json:"created"`
	Updated   int64  `json:"updated"`
	Paid      int64  `json:"paid"`
	Tracking  string `json:"tracking"`
	Refunded  int64  `json:"refunded"`
	Cancelled string `json:"cancelled"`
	// Affiliate: the buyer came by an affiliate's link.
	Affiliate bool `json:"affiliate"`
	// Shipping is the seller's part of it.
	Shipping int64 `json:"shipping"`
}

// Move is a change of the seller's balance.
type Move struct {
	ID         int64  `json:"id"`
	Type       string `json:"type"`
	Amount     int64  `json:"amount"`
	Balance    int64  `json:"balance"`
	At         int64  `json:"at"`
	Order      string `json:"order"`
	Withdrawal int64  `json:"withdrawal"`
	Note       string `json:"note"`
}

// Total is what the buyer pays for the goods.
func (o *Order) Total() int64 {
	var t int64
	for _, l := range o.Lines {
		t += l.Paid * int64(l.Qty)
	}
	return t
}

// Fees are about what Shopee takes.
func (o *Order) Fees() (commission, service, transaction int64) {
	net := o.Total() - o.Refunded
	return net * 8 / 100, net * 4 / 100, net * 2 / 100
}

// Commission is the affiliate's.
func (o *Order) Commission() int64 {
	if !o.Affiliate {
		return 0
	}
	return (o.Total() - o.Refunded) * 5 / 100
}

// shipping is free for a buyer who sent it back.
func (o *Order) shipping() int64 {
	if o.Refunded > 0 {
		return 0
	}
	return o.Shipping
}

func (o *Order) Income() int64 {
	a, b, c := o.Fees()
	return o.Total() - o.Refunded - a - b - c - o.Commission() - o.shipping()
}

type state struct {
	Items   []Item  `json:"items"`
	Orders  []Order `json:"orders"`
	Moves   []Move  `json:"moves"`
	Access  string  `json:"access"`
	Refresh string  `json:"refresh"`
	Until   int64   `json:"until"`
	Code    string  `json:"code"`
	NextID  int64   `json:"next_id"`
	// base is where its pictures are.
	base string
}

type Simulator struct {
	store   Store
	catalog Catalog
	baseURL string
	pushURL string
	http    *http.Client

	mu sync.Mutex
	// photos are lost with a restart; a plain one is shown then.
	photos map[string][]byte
	loaded bool
	s      state
}

func New(store Store, catalog Catalog, publicURL, pushPath string) *Simulator {
	base := strings.TrimRight(publicURL, "/")
	return &Simulator{store: store, catalog: catalog, baseURL: base + Path, pushURL: base + pushPath, http: &http.Client{Timeout: 10 * time.Second}}
}

// Config makes the real client talk to the simulator.
func (m *Simulator) Config() shopee.Config {
	return shopee.Config{PartnerID: PartnerID, PartnerKey: PartnerKey, PushKey: PushKey, Host: m.baseURL, AuthURL: m.baseURL + "/auth"}
}

// with runs fn on the state and keeps it.
func (m *Simulator) with(ctx context.Context, fn func(s *state) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.loaded {
		if _, err := m.store.Get(ctx, settingsKey, &m.s); err != nil {
			return err
		}
		m.loaded, m.s.base = true, m.baseURL
	}
	if err := fn(&m.s); err != nil {
		return err
	}
	return m.store.Put(ctx, settingsKey, m.s)
}

func (s *state) id() int64 {
	if s.NextID == 0 {
		s.NextID = 2200000000
	}
	s.NextID++
	return s.NextID
}

// stock fills an empty shop: the store's products, and two the store does not
// know. Products the store makes later are for it to publish.
func (m *Simulator) stock(ctx context.Context) error {
	return m.with(ctx, func(s *state) error {
		var list []entity.MarketplaceSample
		if len(s.Items) == 0 {
			var err error
			if list, err = m.catalog(ctx); err != nil {
				return err
			}
			id := s.id()
			s.Items = append(s.Items, Item{ID: id, Name: "Gantungan Kunci (belum ada di toko)",
				Models: []Model{{SKU: "SHP-GANTUNGAN", Price: 15000, Stock: 25}}})
		}
		m.sample(s)
		for _, p := range list {
			i := slices.IndexFunc(s.Items, func(it Item) bool { return it.ProductID == p.ProductID })
			if i < 0 {
				s.Items = append(s.Items, Item{ID: s.id(), ProductID: p.ProductID, Name: p.Name, Image: p.ImageURL})
				i = len(s.Items) - 1
			}
			it := &s.Items[i]
			if slices.ContainsFunc(it.Models, func(x Model) bool { return x.VariantID == p.VariantID }) {
				continue
			}
			x := Model{VariantID: p.VariantID, Name: p.Variation, SKU: p.SKU, Price: p.Price, Stock: 10}
			if p.Variation != "" {
				x.ID = s.id()
			}
			it.Models = append(it.Models, x)
		}
		return nil
	})
}

func (s *state) balance() int64 {
	if len(s.Moves) == 0 {
		return 0
	}
	return s.Moves[len(s.Moves)-1].Balance
}

func (s *state) pay(m Move) {
	m.ID, m.At, m.Balance = s.id(), clock.Now().Unix(), s.balance()+m.Amount
	s.Moves = append(s.Moves, m)
	if len(s.Moves) > 500 {
		s.Moves = s.Moves[1:]
	}
}

// Movements a seller may cause: what they are called at Shopee, and their sign.
var Movements = map[string]struct {
	Type, Note string
	Sign       int64
}{
	"ads":       {"PAID_ADS_CHARGE", "", -1},
	"withdraw":  {"WITHDRAWAL_CREATED", "", -1},
	"affiliate": {"AFFILIATE_FEE_DEDUCT", "", -1},
	"penalty":   {"ADJUSTMENT_MINUS", "Selisih ongkir", -1},
	"bonus":     {"ADJUSTMENT_ADD", "Kompensasi paket hilang", 1},
	"loan":      {"SELLER_LOAN_REPAYMENT", "Cicilan pinjaman penjual", -1},
}

// Move changes the balance as a seller or Shopee would.
func (m *Simulator) Move(ctx context.Context, action string, amount int64) error {
	return m.with(ctx, func(s *state) error {
		if action == "withdraw_cancel" {
			for i := len(s.Moves) - 1; i >= 0; i-- {
				w := s.Moves[i]
				if w.Type == "WITHDRAWAL_CREATED" && !slices.ContainsFunc(s.Moves[i+1:], func(x Move) bool { return x.Withdrawal == w.Withdrawal }) {
					s.pay(Move{Type: "WITHDRAWAL_CANCELLED", Amount: -w.Amount, Withdrawal: w.Withdrawal})
					return nil
				}
			}
			return ErrUnknown
		}
		k, ok := Movements[action]
		if !ok || amount < 1 || amount > 1_000_000_000 {
			return ErrUnknown
		}
		x := Move{Type: k.Type, Note: k.Note, Amount: k.Sign * amount}
		if action == "withdraw" {
			x.Withdrawal = s.id()
		}
		s.pay(x)
		return nil
	})
}

// Balance is what its page shows of it, the newest first.
func (m *Simulator) Balance(ctx context.Context) (balance int64, moves []Move, err error) {
	err = m.with(ctx, func(s *state) error {
		balance, moves = s.balance(), slices.Clone(s.Moves)
		slices.Reverse(moves)
		return nil
	})
	return balance, moves, err
}

func (s *state) model(item, model int64) (*Item, *Model) {
	for i := range s.Items {
		if s.Items[i].ID != item {
			continue
		}
		for j := range s.Items[i].Models {
			if s.Items[i].Models[j].ID == model {
				return &s.Items[i], &s.Items[i].Models[j]
			}
		}
	}
	return nil, nil
}

// View is what its page shows.
func (m *Simulator) View(ctx context.Context) (items []Item, orders []Order, err error) {
	if err := m.stock(ctx); err != nil {
		return nil, nil, err
	}
	err = m.with(ctx, func(s *state) error {
		items, orders = slices.Clone(s.Items), slices.Clone(s.Orders)
		slices.Reverse(orders)
		return nil
	})
	return items, orders, err
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var ErrUnknown = errors.New("unknown product, order or action")

// Terms of an order that cost the seller.
type Terms struct {
	// Off is the seller's discount in percent.
	Off       int
	Affiliate bool
	Shipping  int64
}

// Buy places an order.
func (m *Simulator) Buy(ctx context.Context, item, model int64, qty int, paid bool, t Terms) (string, error) {
	now, off := clock.Now(), t.Off
	o := Order{Number: now.Format("060102") + strings.ToUpper(random(4)), Status: "UNPAID", Buyer: "pembeli_" + random(2), Created: now.Unix(),
		Updated: now.Unix(), Affiliate: t.Affiliate, Shipping: t.Shipping}
	if paid {
		o.Status, o.Paid = "READY_TO_SHIP", now.Unix()
	}
	if err := m.with(ctx, func(s *state) error {
		it, x := s.model(item, model)
		if x == nil || qty < 1 || qty > 1000 || off < 0 || off > 90 || t.Shipping < 0 || t.Shipping > 1_000_000 {
			return ErrUnknown
		}
		x.Stock = max(0, x.Stock-qty)
		o.Lines = []Line{{ItemID: it.ID, ModelID: x.ID, Name: it.Name, Variant: x.Name, SKU: x.SKU, Qty: qty, Price: x.Price,
			Paid: x.Price * int64(100-off) / 100}}
		s.Orders = append(s.Orders, o)
		if len(s.Orders) > 200 {
			s.Orders = s.Orders[1:]
		}
		return nil
	}); err != nil {
		return "", err
	}
	m.push(o.Number, o.Status)
	return o.Number, nil
}

// Actions an order may take from its status.
func Actions(o Order) []string {
	switch o.Status {
	case "UNPAID":
		return []string{"pay", "cancel"}
	case "READY_TO_SHIP":
		return []string{"pack", "ask_cancel", "cancel"}
	case "IN_CANCEL":
		return []string{"cancel", "pack"}
	case "PROCESSED":
		return []string{"ship", "cancel"}
	case "SHIPPED":
		return []string{"deliver", "fail"}
	case "TO_CONFIRM_RECEIVE":
		return []string{"complete", "ask_return"}
	case "TO_RETURN":
		return []string{"refund", "complete"}
	}
	return nil
}

var moves = map[string]string{"pay": "READY_TO_SHIP", "pack": "PROCESSED", "ask_cancel": "IN_CANCEL", "cancel": "CANCELLED", "ship": "SHIPPED",
	"deliver": "TO_CONFIRM_RECEIVE", "fail": "CANCELLED", "complete": "COMPLETED", "ask_return": "TO_RETURN", "refund": "COMPLETED"}

func (m *Simulator) Act(ctx context.Context, number, action string) error {
	status := ""
	err := m.with(ctx, func(s *state) error {
		i := slices.IndexFunc(s.Orders, func(o Order) bool { return o.Number == number })
		if i < 0 || !slices.Contains(Actions(s.Orders[i]), action) {
			return ErrUnknown
		}
		o := &s.Orders[i]
		o.Status, o.Updated = moves[action], max(clock.Now().Unix(), o.Updated+1)
		switch action {
		case "pay":
			o.Paid = o.Updated
		case "pack":
			o.Tracking = "SPXID" + strings.ToUpper(random(5))
		case "cancel":
			o.Cancelled = "Pembeli berubah pikiran"
			for _, l := range o.Lines {
				if _, x := s.model(l.ItemID, l.ModelID); x != nil {
					x.Stock += l.Qty
				}
			}
		case "fail":
			o.Cancelled = "Pengiriman gagal"
		case "refund":
			o.Refunded = o.Total()
		}
		status = o.Status
		if in := o.Income(); status == "COMPLETED" && in != 0 {
			kind := "ESCROW_VERIFIED_ADD"
			if in < 0 {
				kind = "ESCROW_VERIFIED_MINUS"
			}
			s.pay(Move{Type: kind, Amount: in, Order: o.Number})
		}
		return nil
	})
	if err == nil {
		m.push(number, status)
	}
	return err
}

// push sends what Shopee would, signed the same way.
func (m *Simulator) push(number, status string) {
	now := clock.Now().Unix()
	body, _ := json.Marshal(map[string]any{"code": 3, "shop_id": ShopID, "timestamp": now,
		"data": map[string]any{"ordersn": number, "status": status, "update_time": now}})
	go func() {
		req, err := http.NewRequest(http.MethodPost, m.pushURL, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", shopee.Sign(PushKey, m.pushURL+"|"+string(body)))
		res, err := m.http.Do(req)
		if err != nil {
			logger.Warn("the shopee simulator could not send its push", "error", err)
			return
		}
		_ = res.Body.Close()
	}()
}

// Authorize is the owner's yes: the address to go back to.
func (m *Simulator) Authorize(ctx context.Context, redirect, back string) (string, error) {
	u, err := url.Parse(redirect)
	// Only back to this server.
	if err != nil || !strings.HasPrefix(redirect, strings.TrimSuffix(m.baseURL, Path)+"/") {
		return "", ErrUnknown
	}
	code := random(12)
	if err := m.with(ctx, func(s *state) error { s.Code = code; return nil }); err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("code", code)
	q.Set("shop_id", strconv.Itoa(ShopID))
	q.Set("state", back)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// --- The API -----------------------------------------------------------------------

type refusal struct{ code, message string }

func (r refusal) Error() string { return r.code }

// ServeHTTP answers the paths below Path.
func (m *Simulator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, Path)
	out, err := m.answer(r.Context(), path, r)
	body := map[string]any{"error": "", "message": "", "request_id": random(8)}
	var no refusal
	switch {
	case errors.As(err, &no):
		body["error"], body["message"] = no.code, no.message
	case err != nil:
		body["error"], body["message"] = "error_server", err.Error()
	case strings.HasPrefix(path, "/api/v2/auth/") || path == "/api/v2/shop/get_shop_info":
		for k, v := range out {
			body[k] = v
		}
	default:
		body["response"] = out
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

type obj = map[string]any

func (m *Simulator) answer(ctx context.Context, path string, r *http.Request) (obj, error) {
	q := r.URL.Query()
	token, shop := q.Get("access_token"), q.Get("shop_id")
	if q.Get("partner_id") != strconv.Itoa(PartnerID) ||
		q.Get("sign") != shopee.Sign(PartnerKey, q.Get("partner_id")+path+q.Get("timestamp")+token+shop) {
		return nil, refusal{"error_sign", "Wrong sign."}
	}
	if ts, _ := strconv.ParseInt(q.Get("timestamp"), 10, 64); clock.Now().Unix()-ts > 300 {
		return nil, refusal{"error_param", "The timestamp is too old."}
	}
	if path == "/api/v2/media_space/upload_image" {
		return m.upload(r)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(path, "/api/v2/auth/") {
		return m.auth(ctx, path, raw)
	}
	if path == "/api/v2/product/get_item_list" {
		if err := m.stock(ctx); err != nil {
			return nil, err
		}
	}
	var out obj
	return out, m.with(ctx, func(s *state) error {
		if shop != strconv.Itoa(ShopID) || token == "" || token != s.Access || s.Until < clock.Now().Unix() {
			return refusal{"error_auth", "Invalid access_token."}
		}
		out, err = s.shop(path, q, raw)
		return err
	})
}

func (m *Simulator) auth(ctx context.Context, path string, raw []byte) (obj, error) {
	var in struct {
		Code    string `json:"code"`
		Refresh string `json:"refresh_token"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, refusal{"error_param", "Unreadable body."}
	}
	var out obj
	return out, m.with(ctx, func(s *state) error {
		// Both work once.
		if strings.HasSuffix(path, "/token/get") && !strings.Contains(path, "access_token") {
			if in.Code == "" || in.Code != s.Code {
				return refusal{"error_auth", "Invalid code."}
			}
			s.Code = ""
		} else if in.Refresh == "" || in.Refresh != s.Refresh {
			return refusal{"error_auth", "Invalid refresh_token."}
		}
		s.Access, s.Refresh, s.Until = random(16), random(16), clock.Now().Add(tokenTTL).Unix()
		out = obj{"access_token": s.Access, "refresh_token": s.Refresh, "expire_in": int(tokenTTL.Seconds()), "shop_id_list": []int{ShopID}}
		return nil
	})
}

func (s *state) order(number string) (*Order, error) {
	for i := range s.Orders {
		if s.Orders[i].Number == number {
			return &s.Orders[i], nil
		}
	}
	return nil, refusal{"error_not_found", "The order is not found."}
}

func price(v int64) []obj { return []obj{{"current_price": v, "original_price": v}} }

func stock(n int) obj { return obj{"summary_info": obj{"total_available_stock": n}} }

func (s *state) shop(path string, q url.Values, raw []byte) (obj, error) {
	switch path {
	case "/api/v2/shop/get_shop_info":
		return obj{"shop_name": "Toko Simulasi", "region": "ID", "status": "NORMAL"}, nil

	case "/api/v2/order/get_order_list":
		from, _ := strconv.ParseInt(q.Get("time_from"), 10, 64)
		to, _ := strconv.ParseInt(q.Get("time_to"), 10, 64)
		if to-from > 15*24*3600 {
			return nil, refusal{"error_param", "The time range is at most 15 days."}
		}
		list := []obj{}
		for _, o := range s.Orders {
			if o.Updated >= from && o.Updated <= to {
				list = append(list, obj{"order_sn": o.Number})
			}
		}
		return obj{"more": false, "next_cursor": "", "order_list": list}, nil

	case "/api/v2/order/get_order_detail":
		o, err := s.order(q.Get("order_sn_list"))
		if err != nil {
			return nil, err
		}
		items := make([]obj, len(o.Lines))
		for i, l := range o.Lines {
			items[i] = obj{"item_id": l.ItemID, "model_id": l.ModelID, "item_name": l.Name, "item_sku": l.SKU, "model_name": l.Variant,
				"model_sku": l.SKU, "model_quantity_purchased": l.Qty, "model_original_price": l.Price, "model_discounted_price": l.Paid}
		}
		d := obj{"order_sn": o.Number, "order_status": o.Status, "cod": false, "create_time": o.Created, "update_time": o.Updated,
			"pay_time": o.Paid, "buyer_username": o.Buyer, "shipping_carrier": "SPX Standard", "cancel_reason": o.Cancelled,
			"fulfillment_flag": "fulfilled_by_local_seller", "recipient_address": obj{"name": "B****i", "city": "KOTA BANDUNG"}, "item_list": items}
		if o.Tracking != "" {
			d["package_list"] = []obj{{"package_number": "OFG" + o.Number}}
		}
		return obj{"order_list": []obj{d}}, nil

	case "/api/v2/logistics/get_tracking_number":
		o, err := s.order(q.Get("order_sn"))
		if err != nil {
			return nil, err
		}
		return obj{"tracking_number": o.Tracking}, nil

	case "/api/v2/payment/get_escrow_detail":
		o, err := s.order(q.Get("order_sn"))
		if err != nil {
			return nil, err
		}
		if o.Status == "CANCELLED" {
			return obj{}, nil
		}
		commission, service, transaction := o.Fees()
		return obj{"order_sn": o.Number, "order_income": obj{"escrow_amount": o.Income(), "escrow_amount_after_adjustment": o.Income(),
			"commission_fee": commission, "service_fee": service, "seller_transaction_fee": transaction, "withholding_tax": 0,
			"voucher_from_seller": 0, "seller_return_refund": -o.Refunded,
			"order_ams_commission_fee": o.Commission(), "actual_shipping_fee": 9000 + o.shipping(), "buyer_paid_shipping_fee": 9000}}, nil

	case "/api/v2/payment/get_wallet_transaction_list":
		from, _ := strconv.ParseInt(q.Get("create_time_from"), 10, 64)
		to, _ := strconv.ParseInt(q.Get("create_time_to"), 10, 64)
		if to-from > 15*24*3600 {
			return nil, refusal{"error_param", "The time range is at most 15 days."}
		}
		no, _ := strconv.Atoi(q.Get("page_no"))
		size, _ := strconv.Atoi(q.Get("page_size"))
		list := []obj{}
		for i := len(s.Moves) - 1; i >= 0; i-- {
			if x := s.Moves[i]; x.At >= from && x.At <= to {
				flow := "MONEY_IN"
				if x.Amount < 0 {
					flow = "MONEY_OUT"
				}
				list = append(list, obj{"transaction_id": x.ID, "status": "COMPLETED", "transaction_type": x.Type, "amount": x.Amount,
					"current_balance": x.Balance, "create_time": x.At, "order_sn": x.Order, "withdrawal_id": x.Withdrawal, "reason": x.Note, "money_flow": flow})
			}
		}
		start := min(len(list), max(no, 0)*max(size, 1))
		end := min(len(list), start+max(size, 1))
		return obj{"transaction_list": list[start:end], "more": end < len(list)}, nil

	case "/api/v2/product/get_item_list":
		offset, _ := strconv.Atoi(q.Get("offset"))
		size, _ := strconv.Atoi(q.Get("page_size"))
		end := min(len(s.Items), offset+max(size, 1))
		list := []obj{}
		for _, it := range s.Items[min(offset, end):end] {
			list = append(list, obj{"item_id": it.ID, "item_status": it.status()})
		}
		return obj{"item": list, "total_count": len(s.Items), "has_next_page": end < len(s.Items), "next_offset": end}, nil

	case "/api/v2/product/get_item_base_info":
		list := []obj{}
		for part := range strings.SplitSeq(q.Get("item_id_list"), ",") {
			for _, it := range s.Items {
				if strconv.FormatInt(it.ID, 10) != part {
					continue
				}
				d := obj{"item_id": it.ID, "item_name": it.Name, "item_status": it.status(), "has_model": it.varied(), "description": it.Text,
					"weight": strconv.FormatFloat(float64(it.Weight)/1000, 'f', -1, 64), "image": obj{"image_url_list": it.photos()}}
				if !it.varied() {
					x := it.Models[0]
					d["item_sku"], d["price_info"], d["stock_info_v2"] = x.SKU, price(x.Price), stock(x.Stock)
				}
				list = append(list, d)
			}
		}
		return obj{"item_list": list}, nil

	case "/api/v2/product/get_model_list":
		id, _ := strconv.ParseInt(q.Get("item_id"), 10, 64)
		list, tiers := []obj{}, []obj{}
		for _, it := range s.Items {
			if it.ID == id {
				for _, t := range it.Tiers {
					options := make([]obj, len(t.Options))
					for i, o := range t.Options {
						options[i] = obj{"option": o}
					}
					tiers = append(tiers, obj{"name": t.Name, "option_list": options})
				}
			}
			for _, x := range it.Models {
				if it.ID == id {
					list = append(list, obj{"model_id": x.ID, "model_sku": x.SKU, "model_name": x.Name, "price_info": price(x.Price),
						"stock_info_v2": stock(x.Stock), "tier_index": x.Tier, "weight": strconv.FormatFloat(float64(x.Weight)/1000, 'f', -1, 64)})
				}
			}
		}
		return obj{"tier_variation": tiers, "model": list}, nil

	case "/api/v2/product/update_stock":
		var in struct {
			ItemID int64 `json:"item_id"`
			List   []struct {
				ModelID int64 `json:"model_id"`
				Seller  []struct {
					Stock int `json:"stock"`
				} `json:"seller_stock"`
			} `json:"stock_list"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, refusal{"error_param", "Unreadable body."}
		}
		ok, failed := []obj{}, []obj{}
		for _, l := range in.List {
			_, x := s.model(in.ItemID, l.ModelID)
			if x == nil || len(l.Seller) == 0 {
				failed = append(failed, obj{"model_id": l.ModelID, "failed_reason": "The model is not found."})
				continue
			}
			x.Stock = l.Seller[0].Stock
			ok = append(ok, obj{"model_id": l.ModelID, "stock": x.Stock})
		}
		return obj{"success_list": ok, "failure_list": failed}, nil
	}
	return s.products(path, q, raw)
}

func (it *Item) varied() bool { return len(it.Models) > 1 || it.Models[0].ID != 0 }
