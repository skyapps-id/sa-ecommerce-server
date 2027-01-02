package shopee

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/marketplace"
)

var ctx = context.Background()

func TestSign(t *testing.T) {
	const ts = "1655714431"
	for want, text := range map[string]string{
		"bfd95b21eda3ed2c80e9373e8c0ce80bdc39b2dc02e4c6dc19e1413c75f8ab09": "2001887/api/v2/public/get_shops_by_partner" + ts,
		"9fdae5aeed86e753249982ec04aa54339280f12d3f456b9e3f7d8ee91e66a2b3": "2001887/api/v2/shop/get_shop_info" + ts +
			"59777174636562737266615546704c6d" + "14701711",
	} {
		if got := Sign("test_partner_key", text); got != want {
			t.Errorf("%s: %s", text, got)
		}
	}
}

func TestReadPush(t *testing.T) {
	c := New(Config{PushKey: "test_partner_key"})
	const at = "https://erp.example.com/api/v1/marketplace/webhooks/shopee"
	body := `{"code":3,"shop_id":54804,"timestamp":1760241600,"data":{"ordersn":"251012ABCD1234","status":"READY_TO_SHIP","completed_scenario":"","update_time":1760241600}}`
	const sign = "7f0d69d6ddf024295cd7276e4c7834853c6ed78bf58c8bec8c8256c7241b7dfa"
	p, err := c.ReadPush(sign, at, []byte(body))
	if err != nil || p == nil || p.Number != "251012ABCD1234" || len(p.ShopIDs) != 1 || p.ShopIDs[0] != "54804" {
		t.Fatalf("%+v, %v", p, err)
	}
	if _, err := c.ReadPush(sign, at, []byte(body+" ")); !errors.Is(err, marketplace.ErrSignature) {
		t.Fatal("a changed body passed", err)
	}
	if _, err := New(Config{}).ReadPush(Sign("", at+"|"+body), at, []byte(body)); !errors.Is(err, marketplace.ErrSignature) {
		t.Fatal("no push key must let nothing in", err)
	}
	for body, revoked := range map[string]bool{`{"code":2,"shop_id":1,"data":{"shop_id":1}}`: true, `{"code":0,"data":"test"}`: false, `{"code":3,"data":{}}`: false, `[]`: false} {
		p, err := c.ReadPush(Sign("test_partner_key", at+"|"+body), at, []byte(body))
		if err != nil || (p != nil && p.Revoked) != revoked {
			t.Errorf("%s: %+v, %v", body, p, err)
		}
	}
}

func serve(t *testing.T, answers map[string]string) *Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("sign") != Sign("key", q.Get("partner_id")+r.URL.Path+q.Get("timestamp")+q.Get("access_token")+q.Get("shop_id")) {
			t.Error("wrong signature on", r.URL.Path)
		}
		a, ok := answers[r.URL.Path]
		if !ok {
			t.Error("unexpected call", r.URL.Path)
		}
		_, _ = w.Write([]byte(a))
	}))
	t.Cleanup(s.Close)
	return New(Config{PartnerID: 7, PartnerKey: "key", Host: s.URL, AuthURL: "https://auth"})
}

func TestOrder(t *testing.T) {
	c := serve(t, map[string]string{
		pathOrder: `{"error":"","response":{"order_list":[{"order_sn":"A1","order_status":"PROCESSED","cod":true,"create_time":1760241600,"update_time":"1760241700",
			"pay_time":null,"buyer_username":"ani","recipient_address":{"name":"A***i","city":"BANDUNG"},"package_list":[{"package_number":"P1"}],
			"item_list":[{"item_id":123456789012345,"model_id":0,"item_name":"Kaos","item_sku":"K1","model_sku":"","model_quantity_purchased":2,
			"model_original_price":50000.0,"model_discounted_price":"45000"},{"item_id":"9","model_id":"77","item_name":"Topi","model_sku":"T1",
			"model_quantity_purchased":1,"model_original_price":10000,"model_discounted_price":0}]}]}}`,
		pathTracking: `{"error":"","response":{"tracking_number":"SPX1"}}`,
	})
	o, err := c.Order(ctx, marketplace.Access{ShopID: "5", Token: "t"}, "A1")
	if err != nil {
		t.Fatal(err)
	}
	if o.Status != entity.MarketPacked || !o.COD || o.PaidAt != nil || o.TrackingNo != "SPX1" || o.UpdatedAt.Unix() != 1760241700 || len(o.Lines) != 2 {
		t.Fatalf("%+v", o)
	}
	if a, b := o.Lines[0], o.Lines[1]; a.ItemID != "123456789012345" || a.ModelID != "0" || a.SKU != "K1" || a.Discounted.String() != "45000" ||
		b.ModelID != "77" || b.Discounted.String() != "10000" {
		t.Fatalf("%+v", o.Lines)
	}
}

func TestIncome(t *testing.T) {
	c := serve(t, map[string]string{pathIncome: `{"error":"","response":{"order_income":{"escrow_amount":90000,"escrow_amount_after_adjustment":88000.4,
		"commission_fee":8000,"service_fee":"4000","withholding_tax":500,"seller_return_refund":-1000,"actual_shipping_fee":9000,"buyer_paid_shipping_fee":4000,"shopee_shipping_rebate":5000,
		"order_ams_commission_fee":700,"reverse_shipping_fee":6000,"rsf_seller_protection_fee_claim_amount":2000,"seller_coin_cash_back":-50}}}`})
	in, err := c.Income(ctx, marketplace.Access{}, "A1")
	if err != nil || in.Payout.String() != "90000" || in.Tax.String() != "500" || in.Details["commission"].String() != "8000" {
		t.Fatalf("%+v, %v", in, err)
	}
	// What came after the payout is the wallet's to say.
	if in.Affiliate.String() != "700" || in.Shipping.String() != "4000" || in.Voucher.String() != "50" {
		t.Fatalf("%+v", in)
	}
	if _, there := in.Details["shipping"]; there {
		t.Fatal("shipping the buyer and Shopee paid is no cost of the seller")
	}
	if in, err := serve(t, map[string]string{pathIncome: `{"error":"","response":{}}`}).Income(ctx, marketplace.Access{}, "A1"); in != nil || err != nil {
		t.Fatal(in, err)
	}
}

func TestRefusals(t *testing.T) {
	for code, ok := range map[string]func(e *marketplace.Error) bool{
		"shop_no_linked":   func(e *marketplace.Error) bool { return e.Revoked },
		"error_rate_limit": func(e *marketplace.Error) bool { return e.Limited && !e.Revoked },
		"error_auth":       func(e *marketplace.Error) bool { return e.Stale && !e.Revoked },
	} {
		_, err := serve(t, map[string]string{pathIncome: `{"error":"` + code + `","message":"no"}`}).Income(ctx, marketplace.Access{}, "A1")
		var no *marketplace.Error
		if !errors.As(err, &no) || !ok(no) {
			t.Errorf("%s: %v", code, err)
		}
	}
	_, err := serve(t, map[string]string{pathRefresh: `{"error":"error_auth","message":"used"}`}).Refresh(ctx, "5", "old")
	var no *marketplace.Error
	if !errors.As(err, &no) || !no.Revoked {
		t.Error("a refused refresh token is the end of the connection:", err)
	}
	// An address in an error would carry the token.
	c := New(Config{PartnerID: 7, PartnerKey: "key", Host: "http://127.0.0.1:1"})
	if _, err := c.Order(ctx, marketplace.Access{ShopID: "5", Token: "very-secret"}, "A1"); err == nil || strings.Contains(err.Error(), "very-secret") {
		t.Error(err)
	}
}

func TestChangedSplitsTheTime(t *testing.T) {
	var windows int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		windows++
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "", "response": map[string]any{"order_list": []any{map[string]any{"order_sn": "A1"}}}})
	}))
	defer s.Close()
	now := time.Now()
	got, err := New(Config{Host: s.URL}).Changed(ctx, marketplace.Access{}, now.AddDate(0, 0, -40), now)
	if err != nil || windows != 3 || len(got) != 1 {
		t.Fatal(got, windows, err)
	}
}

func TestListings(t *testing.T) {
	c := serve(t, map[string]string{
		pathItems: `{"error":"","response":{"item":[{"item_id":1},{"item_id":2}],"has_next_page":false,"next_offset":0}}`,
		pathItem: `{"error":"","response":{"item_list":[{"item_id":1,"item_name":"Topi","item_sku":"T","item_status":"NORMAL","price_info":[{"current_price":5000}],
			"stock_info_v2":{"summary_info":{"total_available_stock":3}}},{"item_id":2,"item_name":"Kaos","item_status":"UNLIST","has_model":true}]}}`,
		pathModels: `{"error":"","response":{"tier_variation":[{"option_list":[{"option":"M"},{"option":"L"}]},{"option_list":[{"option":"Merah"}]}],
			"model":[{"model_id":21,"model_sku":"K-L","tier_index":[1,0],"price_info":[{"current_price":9000}]}]}}`,
	})
	got, err := c.Listings(ctx, marketplace.Access{})
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	if a, b := got[0], got[1]; a.ModelID != "0" || a.Stock == nil || *a.Stock != 3 || a.Status != "active" ||
		b.ModelID != "21" || b.Variation != "L, Merah" || b.SKU != "K-L" || b.Status != "inactive" || b.Stock != nil {
		t.Fatalf("%+v", got)
	}
}

func TestAuthorizeURL(t *testing.T) {
	u, err := url.Parse(New(Config{PartnerID: 7, AuthURL: "https://open.shopee.com/auth"}).AuthorizeURL("https://api.toko.id/cb", "s s"))
	if err != nil {
		t.Fatal(err)
	}
	if q := u.Query(); q.Get("redirect_uri") != "https://api.toko.id/cb" || q.Get("state") != "s s" || q.Get("partner_id") != "7" {
		t.Fatal(u)
	}
}

func TestWallet(t *testing.T) {
	c := serve(t, map[string]string{pathWallet: `{"error":"","response":{"more":false,"transaction_list":[
		{"transaction_id":9,"status":"COMPLETED","transaction_type":"450","amount":5000,"current_balance":70000,"create_time":1700000300},
		{"transaction_id":8,"status":"COMPLETED","transaction_type":"PAID_ADS_CHARGE","amount":-5000,"current_balance":75000,"create_time":1700000300},
		{"transaction_id":7,"status":"PENDING","transaction_type":"ADJUSTMENT_ADD","amount":10,"current_balance":1,"create_time":1700000400},
		{"transaction_id":6,"status":"FAILED","transaction_type":"PAID_ADS_CHARGE","amount":-10,"create_time":1700000200},
		{"transaction_id":5,"status":"COMPLETED","transaction_type":"WITHDRAWAL_COMPLETED","amount":-100,"create_time":1700000200,"withdrawal_id":3},
		{"transaction_id":4,"status":"PENDING","transaction_type":"WITHDRAWAL_CREATED","amount":100,"money_flow":"MONEY_OUT","create_time":1700000100,"withdrawal_id":3},
		{"transaction_id":3,"status":"COMPLETED","transaction_type":"BRAND_NEW","amount":250,"money_flow":"MONEY_OUT","create_time":1700000050,"reason":"baru"},
		{"transaction_id":2,"status":"COMPLETED","transaction_type":"ESCROW_VERIFIED_ADD","amount":80000,"create_time":1700000000,"order_sn":"A1","withdrawal_id":0}]}}`})
	w, err := c.Wallet(ctx, marketplace.Access{}, time.Unix(1700000000, 0), time.Unix(1700001000, 0))
	if err != nil || w.Balance == nil || w.Balance.String() != "70000" {
		t.Fatalf("%+v, %v", w, err)
	}
	var got []string
	for _, e := range w.Entries {
		got = append(got, strings.Join([]string{e.ID, e.Kind, e.Amount.String(), e.OrderNumber + e.WithdrawalID + e.Note}, " "))
	}
	want := "9 ads -5000 |8 ads -5000 |4 withdrawal -100 3|3 other -250 baru|2 order 80000 A1"
	if s := strings.Join(got, "|"); s != want {
		t.Fatal(s)
	}
}
