// Package shopee talks to the Shopee Open Platform, API v2 (RFC 0031).
package shopee

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/httpjson"
	"sa-ecommerce/server/internal/ports/marketplace"
)

var _ marketplace.Client = (*Client)(nil)

const (
	pathToken    = "/api/v2/auth/token/get"
	pathRefresh  = "/api/v2/auth/access_token/get"
	pathShop     = "/api/v2/shop/get_shop_info"
	pathOrders   = "/api/v2/order/get_order_list"
	pathOrder    = "/api/v2/order/get_order_detail"
	pathTracking = "/api/v2/logistics/get_tracking_number"
	pathIncome   = "/api/v2/payment/get_escrow_detail"
	pathWallet   = "/api/v2/payment/get_wallet_transaction_list"
	pathItems    = "/api/v2/product/get_item_list"
	pathItem     = "/api/v2/product/get_item_base_info"
	pathModels   = "/api/v2/product/get_model_list"
	pathStock    = "/api/v2/product/update_stock"

	// The most the API takes at once.
	ordersWindow = 15 * 24 * time.Hour
	walletWindow = 15 * 24 * time.Hour
	pageSize     = 100
	itemsAtOnce  = 50
	modelsAtOnce = 50
)

type Config struct {
	PartnerID  int64
	PartnerKey string
	// PushKey signs the messages Shopee sends; it is not the partner key.
	PushKey string
	// Host serves the API, AuthURL the page where the owner says yes.
	Host    string
	AuthURL string
}

// Hosts of Shopee's two sides.
func Hosts(production bool) (host, auth string) {
	if production {
		return "https://partner.shopeemobile.com", "https://open.shopee.com/auth"
	}
	return "https://openplatform.sandbox.test-stable.shopee.sg", "https://open.sandbox.test-stable.shopee.com/auth"
}

type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Client { return &Client{cfg: cfg, http: httpjson.NewClient(30 * time.Second)} }

// Sign is the signature of every call and push.
func Sign(key, text string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(text))
	return hex.EncodeToString(m.Sum(nil))
}

func (c *Client) AuthorizeURL(redirect, state string) string {
	return c.cfg.AuthURL + "?" + url.Values{"partner_id": {c.partner()}, "auth_type": {"seller"}, "redirect_uri": {redirect},
		"response_type": {"code"}, "state": {state}}.Encode()
}

func (c *Client) partner() string { return strconv.FormatInt(c.cfg.PartnerID, 10) }

func id(field, s string) (int64, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, &marketplace.Error{Code: "invalid_" + field, Message: "not a number"}
	}
	return n, nil
}

func (c *Client) Exchange(ctx context.Context, cb marketplace.Callback) (*marketplace.Token, []marketplace.Shop, error) {
	body := map[string]any{"code": cb.Code, "partner_id": c.cfg.PartnerID}
	key, value := "shop_id", cb.ShopID
	if value == "" {
		key, value = "main_account_id", cb.MainAccountID
	}
	n, err := id(key, value)
	if err != nil {
		return nil, nil, err
	}
	body[key] = n
	var out tokenAnswer
	if err := c.public(ctx, pathToken, body, &out); err != nil {
		return nil, nil, err
	}
	ids := out.ShopIDs
	if cb.ShopID != "" {
		ids = []int64{n}
	}
	shops := make([]marketplace.Shop, len(ids))
	for i, n := range ids {
		shops[i].ID = strconv.FormatInt(n, 10)
		var info struct {
			envelope
			Name string `json:"shop_name"`
		}
		// Only a name: connecting goes on without it.
		if err := c.get(ctx, marketplace.Access{ShopID: shops[i].ID, Token: out.Access}, pathShop, nil, &info); err == nil {
			shops[i].Name = info.Name
		}
	}
	return out.token(), shops, nil
}

func (c *Client) Refresh(ctx context.Context, shopID, refresh string) (*marketplace.Token, error) {
	n, err := id("shop_id", shopID)
	if err != nil {
		return nil, err
	}
	var out tokenAnswer
	err = c.public(ctx, pathRefresh, map[string]any{"refresh_token": refresh, "partner_id": c.cfg.PartnerID, "shop_id": n}, &out)
	var no *marketplace.Error
	if errors.As(err, &no) && !no.Limited && no.Code != "error_server" {
		// A used or expired refresh token never works again.
		no.Revoked = true
	}
	if err != nil {
		return nil, err
	}
	return out.token(), nil
}

func (c *Client) Changed(ctx context.Context, a marketplace.Access, from, to time.Time) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for from.Before(to) {
		end := from.Add(ordersWindow)
		if end.After(to) {
			end = to
		}
		for cursor := ""; ; {
			var page struct {
				envelope
				Response struct {
					More   bool   `json:"more"`
					Cursor string `json:"next_cursor"`
					Orders []struct {
						Number string `json:"order_sn"`
					} `json:"order_list"`
				} `json:"response"`
			}
			if err := c.get(ctx, a, pathOrders, url.Values{"time_range_field": {"update_time"}, "time_from": {unix(from)}, "time_to": {unix(end)},
				"page_size": {strconv.Itoa(pageSize)}, "cursor": {cursor}, "request_order_status_pending": {"true"}}, &page); err != nil {
				return nil, err
			}
			for _, o := range page.Response.Orders {
				if !seen[o.Number] {
					seen[o.Number] = true
					out = append(out, o.Number)
				}
			}
			if cursor = page.Response.Cursor; !page.Response.More || cursor == "" {
				break
			}
		}
		from = end
	}
	return out, nil
}

func unix(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }

// Fields left out of this list are not sent.
const orderFields = "buyer_username,recipient_address,item_list,pay_time,shipping_carrier,package_list,cancel_reason,buyer_cancel_reason,fulfillment_flag"

func (c *Client) Order(ctx context.Context, a marketplace.Access, number string) (*marketplace.Order, error) {
	var out struct {
		envelope
		Response struct {
			Orders []order `json:"order_list"`
		} `json:"response"`
	}
	err := c.get(ctx, a, pathOrder, url.Values{"order_sn_list": {number}, "response_optional_fields": {orderFields},
		"request_order_status_pending": {"true"}}, &out)
	var no *marketplace.Error
	if errors.As(err, &no) && (no.Code == "error_not_found" || no.Code == "order.error_not_found") {
		return nil, marketplace.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(out.Response.Orders) == 0 {
		return nil, marketplace.ErrNotFound
	}
	d := &out.Response.Orders[0]
	o, err := d.read()
	if err != nil {
		return nil, err
	}
	if (o.Status == entity.MarketPacked || o.Status.Left()) && len(d.Packages) > 0 {
		var t struct {
			envelope
			Response struct {
				Number string `json:"tracking_number"`
			} `json:"response"`
		}
		// It may come some minutes after packing; the order goes on without it.
		if err := c.get(ctx, a, pathTracking, url.Values{"order_sn": {number}, "package_number": {d.Packages[0].Number}}, &t); err == nil {
			o.TrackingNo = t.Response.Number
		}
	}
	return o, nil
}

func (c *Client) Income(ctx context.Context, a marketplace.Access, number string) (*marketplace.Income, error) {
	var out struct {
		envelope
		Response struct {
			Income *income `json:"order_income"`
		} `json:"response"`
	}
	if err := c.get(ctx, a, pathIncome, url.Values{"order_sn": {number}}, &out); err != nil {
		return nil, err
	}
	if out.Response.Income == nil || out.Response.Income.Escrow == nil {
		return nil, nil
	}
	return out.Response.Income.read(), nil
}

func (c *Client) Wallet(ctx context.Context, a marketplace.Access, from, to time.Time) (*marketplace.Wallet, error) {
	out := &marketplace.Wallet{}
	seen := map[string]bool{}
	// The newest transaction has the balance; numbers go up within a second.
	var last walletTx
	for from.Before(to) {
		end := from.Add(walletWindow)
		if end.After(to) {
			end = to
		}
		for page := 0; ; page++ {
			var got struct {
				envelope
				Response struct {
					List []walletTx `json:"transaction_list"`
					More bool       `json:"more"`
				} `json:"response"`
			}
			if err := c.get(ctx, a, pathWallet, url.Values{"page_no": {strconv.Itoa(page)}, "page_size": {strconv.Itoa(pageSize)},
				"create_time_from": {unix(from)}, "create_time_to": {unix(end)}}, &got); err != nil {
				return nil, err
			}
			for _, t := range got.Response.List {
				if t.Balance != nil && t.done() && (t.Created > last.Created || t.Created == last.Created && t.ID.after(last.ID)) {
					last = t
				}
				e := t.read()
				if e == nil || seen[e.Type+e.ID] {
					continue
				}
				seen[e.Type+e.ID] = true
				out.Entries = append(out.Entries, *e)
			}
			if !got.Response.More || len(got.Response.List) == 0 {
				break
			}
		}
		from = end
	}
	if at := last.Created.time(); at != nil {
		out.Balance, out.BalanceAt = &last.Balance.Decimal, *at
	}
	return out, nil
}

func (c *Client) Listings(ctx context.Context, a marketplace.Access) ([]marketplace.Listing, error) {
	var ids []string
	seen := map[string]bool{}
	for offset := int64(0); ; {
		var page struct {
			envelope
			Response struct {
				Items []struct {
					ID text `json:"item_id"`
				} `json:"item"`
				More bool   `json:"has_next_page"`
				Next number `json:"next_offset"`
			} `json:"response"`
		}
		if err := c.get(ctx, a, pathItems, url.Values{"offset": {strconv.FormatInt(offset, 10)}, "page_size": {strconv.Itoa(pageSize)},
			"item_status": {"NORMAL", "UNLIST"}}, &page); err != nil {
			return nil, err
		}
		for _, it := range page.Response.Items {
			if s := string(it.ID); s != "" && !seen[s] {
				seen[s] = true
				ids = append(ids, s)
			}
		}
		if next := int64(page.Response.Next); page.Response.More && next > offset {
			offset = next
			continue
		}
		break
	}
	var out []marketplace.Listing
	for len(ids) > 0 {
		n := min(itemsAtOnce, len(ids))
		var base struct {
			envelope
			Response struct {
				Items []item `json:"item_list"`
			} `json:"response"`
		}
		if err := c.get(ctx, a, pathItem, url.Values{"item_id_list": {strings.Join(ids[:n], ",")}}, &base); err != nil {
			return nil, err
		}
		ids = ids[n:]
		for _, it := range base.Response.Items {
			var m models
			if it.HasModel {
				if err := c.get(ctx, a, pathModels, url.Values{"item_id": {string(it.ID)}}, &m); err != nil {
					return nil, err
				}
			}
			out = append(out, it.listings(&m)...)
		}
	}
	return out, nil
}

func (c *Client) SetStock(ctx context.Context, a marketplace.Access, itemID string, levels []marketplace.StockLevel) (map[string]string, error) {
	n, err := id("item_id", itemID)
	if err != nil {
		return nil, err
	}
	refused := map[string]string{}
	for len(levels) > 0 {
		size := min(modelsAtOnce, len(levels))
		list := make([]map[string]any, size)
		for i, l := range levels[:size] {
			model, err := id("model_id", l.ModelID)
			if err != nil {
				return nil, err
			}
			list[i] = map[string]any{"model_id": model, "seller_stock": []map[string]any{{"stock": l.Stock}}}
		}
		levels = levels[size:]
		var out struct {
			envelope
			Response struct {
				Failures []struct {
					Model  text   `json:"model_id"`
					Reason string `json:"failed_reason"`
				} `json:"failure_list"`
			} `json:"response"`
		}
		if err := c.call(ctx, http.MethodPost, pathStock, c.shopQuery(pathStock, a), map[string]any{"item_id": n, "stock_list": list}, &out); err != nil {
			return nil, err
		}
		for _, f := range out.Response.Failures {
			refused[f.Model.or("0")] = f.Reason
		}
	}
	return refused, nil
}

// --- Transport --------------------------------------------------------------------

func (c *Client) query(path, signed string) url.Values {
	ts := unix(clock.Now())
	return url.Values{"partner_id": {c.partner()}, "timestamp": {ts}, "sign": {Sign(c.cfg.PartnerKey, c.partner()+path+ts+signed)}}
}

func (c *Client) shopQuery(path string, a marketplace.Access) url.Values {
	q := c.query(path, a.Token+a.ShopID)
	q.Set("access_token", a.Token)
	q.Set("shop_id", a.ShopID)
	return q
}

func (c *Client) public(ctx context.Context, path string, body any, out answer) error {
	return c.call(ctx, http.MethodPost, path, c.query(path, ""), body, out)
}

func (c *Client) get(ctx context.Context, a marketplace.Access, path string, params url.Values, out answer) error {
	q := c.shopQuery(path, a)
	for k, v := range params {
		q[k] = v
	}
	return c.call(ctx, http.MethodGet, path, q, nil, out)
}

func (c *Client) call(ctx context.Context, method, path string, q url.Values, body any, out answer) error {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
	}
	status, got, err := httpjson.Do(ctx, c.http, method, strings.TrimRight(c.cfg.Host, "/")+path+"?"+q.Encode(), nil, raw)
	if err != nil {
		// The address in it has the token.
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return fmt.Errorf("shopee %s: %w", path, err)
	}
	if err := json.NewDecoder(bytes.NewReader(got)).Decode(out); err != nil {
		return fmt.Errorf("shopee %s: http %d, unreadable answer", path, status)
	}
	// An error is in the body, whatever the status says.
	if h := out.head(); h.Error != "" {
		return refusal(h)
	}
	if status >= http.StatusBadRequest {
		return &marketplace.Error{Code: "http_" + strconv.Itoa(status), Message: path, Limited: status == http.StatusTooManyRequests}
	}
	return nil
}

func refusal(h envelope) *marketplace.Error {
	e := &marketplace.Error{Code: h.Error, Message: h.Message}
	switch h.Error {
	case "error_rate_limit", "error_limit":
		e.Limited = true
	case "shop_no_linked", "partner_shop_no_link", "shop_banned":
		e.Revoked = true
	case "error_auth", "invalid_access_token", "invalid_acceess_token":
		e.Stale = true
	}
	return e
}

// --- Push --------------------------------------------------------------------------

const (
	pushRevoked  = 2
	pushStatus   = 3
	pushTracking = 4
	pushReturn   = 29
)

func (c *Client) ReadPush(signature, address string, body []byte) (*marketplace.Push, error) {
	if c.cfg.PushKey == "" || !hmac.Equal([]byte(Sign(c.cfg.PushKey, address+"|"+string(body))), []byte(signature)) {
		return nil, marketplace.ErrSignature
	}
	var p struct {
		Code   int             `json:"code"`
		ShopID text            `json:"shop_id"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, nil
	}
	var d struct {
		Number  text   `json:"ordersn"`
		Other   text   `json:"order_sn"`
		ShopID  text   `json:"shop_id"`
		ShopIDs []text `json:"shop_id_list"`
	}
	// The test message of the console has no data of this shape.
	_ = json.Unmarshal(p.Data, &d)
	out := &marketplace.Push{Number: d.Number.or(string(d.Other))}
	for _, s := range append([]text{p.ShopID, d.ShopID}, d.ShopIDs...) {
		if s != "" && s != "0" {
			out.ShopIDs = append(out.ShopIDs, string(s))
		}
	}
	switch p.Code {
	case pushStatus, pushTracking, pushReturn:
		if out.Number == "" {
			return nil, nil
		}
		return out, nil
	case pushRevoked:
		out.Number, out.Revoked = "", true
		return out, nil
	}
	return nil, nil
}
