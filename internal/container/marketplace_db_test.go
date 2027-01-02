package container_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/marketplace/shopee"
	"sa-ecommerce/server/internal/gateway/marketplace/simulator"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/router"
	"sa-ecommerce/server/internal/utils"
)

// market is a store with a shop connected to the simulated Shopee, over HTTP
// as in real life.
type market struct {
	*shop
	srv  *httptest.Server
	sim  *simulator.Simulator
	conn entity.MarketplaceShop
}

func openMarket(t *testing.T) *market {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	at := "http://" + srv.Listener.Addr().String()
	s := openShopWith(t, func(cfg *config.Config) {
		cfg.PublicURL, cfg.SettingsSecret = at, strings.Repeat("s", 32)
		cfg.AdminOrigins = []string{"http://admin.test"}
		cfg.Upload.Dir, cfg.Upload.PublicURL = t.TempDir(), at+"/uploads"
	})
	srv.Config.Handler = router.NewWithEcho(&config.Config{PublicURL: at, AdminOrigins: []string{"http://admin.test"}}, s.c)
	srv.Start()
	t.Cleanup(srv.Close)
	m := &market{shop: s, srv: srv, sim: s.c.MarketplaceSimulator}
	uc := s.c.MarketplaceUsecase
	if _, err := uc.SaveApp(ctx, entity.MarketplaceAppInput{Mode: entity.MarketSimulator}); err != nil {
		t.Fatal(err)
	}
	m.connect()
	return m
}

// connect goes the owner's way: the link, the yes, and back.
func (m *market) connect() {
	m.t.Helper()
	link, err := m.c.MarketplaceUsecase.Connect(ctx, m.admin, usecase.MarketplaceConnect{WarehouseID: m.online})
	if err != nil {
		m.t.Fatal(err)
	}
	u, _ := url.Parse(link)
	web := &http.Client{CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if r.URL.Host == "admin.test" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	res, err := web.PostForm(link, url.Values{"redirect_uri": {u.Query().Get("redirect_uri")}, "state": {u.Query().Get("state")}})
	if err != nil {
		m.t.Fatal(err)
	}
	_ = res.Body.Close()
	if to := res.Header.Get("Location"); to != "http://admin.test/settings/shopee?connected=1" {
		m.t.Fatal("came back to ", to, res.Status)
	}
	list, err := m.c.MarketplaceUsecase.Shops(ctx)
	if err != nil || len(list) != 1 {
		m.t.Fatal(list, err)
	}
	m.conn = list[0]
	m.work()
}

func (m *market) work() { m.c.MarketplaceUsecase.Work(ctx) }

// listed finds what the simulator sells under a SKU.
func (m *market) listed(sku string) (item, model int64, stock int) {
	m.t.Helper()
	items, _, err := m.sim.View(ctx)
	if err != nil {
		m.t.Fatal(err)
	}
	for _, it := range items {
		for _, x := range it.Models {
			if x.SKU == sku {
				return it.ID, x.ID, x.Stock
			}
		}
	}
	m.t.Fatal("not listed: ", sku)
	return 0, 0, 0
}

func (m *market) buy(sku string, qty, off int) string {
	m.t.Helper()
	item, model, _ := m.listed(sku)
	no, err := m.sim.Buy(ctx, item, model, qty, true, simulator.Terms{Off: off})
	if err != nil {
		m.t.Fatal(err)
	}
	return m.sync(no)
}

func (m *market) act(no string, actions ...string) {
	m.t.Helper()
	for _, a := range actions {
		if err := m.sim.Act(ctx, no, a); err != nil {
			m.t.Fatal(a, err)
		}
		m.sync(no)
	}
}

// sync waits for the push of an order to come, and works it off.
func (m *market) sync(no string) string {
	m.t.Helper()
	for range 100 {
		var n int
		m.get(&n, "SELECT count(*) FROM marketplace_jobs WHERE number = ? AND run_at <= ?", no, clock.Now())
		if n > 0 {
			m.work()
			return no
		}
		time.Sleep(20 * time.Millisecond)
	}
	m.t.Fatal("no push came for ", no)
	return ""
}

func (m *market) order(no string) *entity.MarketplaceOrder {
	m.t.Helper()
	l, err := m.c.MarketplaceUsecase.Orders(ctx, entity.MarketplaceOrderFilter{Search: no})
	if err != nil || len(l.Items) != 1 {
		m.t.Fatal(no, l, err)
	}
	o, err := m.c.MarketplaceUsecase.Order(ctx, l.Items[0].ID)
	if err != nil {
		m.t.Fatal(err)
	}
	return o
}

// cell is a variant's stock in the shop's warehouse.
func (m *market) cell(i int) (onHand, reserved int) {
	m.t.Helper()
	m.get(&onHand, "SELECT sum(qty_on_hand)::int FROM stock_balances WHERE variant_id = ? AND warehouse_id = ?", m.variants[i], m.online)
	m.get(&reserved, "SELECT sum(qty_reserved)::int FROM stock_balances WHERE variant_id = ? AND warehouse_id = ?", m.variants[i], m.online)
	return onHand, reserved
}

func (m *market) cells(i, onHand, reserved int) {
	m.t.Helper()
	if a, b := m.cell(i); a != onHand || b != reserved {
		m.t.Fatalf("stock %d, reserved %d; want %d and %d", a, b, onHand, reserved)
	}
}

// books are the ledger's balances by system key, debits above 0; the wallet is
// the account of Saldo Shopee.
func (m *market) books() map[string]int {
	m.t.Helper()
	for {
		_, more, err := m.c.LedgerUsecase.Sync(ctx)
		if err != nil {
			m.t.Fatal(err)
		}
		if !more {
			break
		}
	}
	var left int
	m.get(&left, "SELECT count(*) FROM ledger_queue")
	if left > 0 {
		var why string
		m.get(&why, "SELECT string_agg(source || ': ' || error, '; ') FROM ledger_queue")
		m.t.Fatal("journals failed: ", why)
	}
	var raw string
	m.get(&raw, `SELECT COALESCE(json_object_agg(k, v), '{}') FROM (
		SELECT COALESCE(a.system_key, c.system_key, CASE WHEN w.name = 'Saldo Shopee' THEN 'wallet' ELSE a.code END) AS k, sum(l.debit - l.credit)::bigint AS v
		FROM ledger_lines l JOIN ledger_accounts a ON a.id = l.account_id JOIN ledger_journals j ON j.id = l.journal_id AND j.source LIKE 'marketplace%'
		LEFT JOIN ledger_links k ON k.account_id = a.id
		LEFT JOIN expense_categories c ON k.kind = 'expense_category' AND c.id = k.ref_id
		LEFT JOIN cash_accounts w ON k.kind = 'cash_account' AND w.id = k.ref_id
		GROUP BY 1 HAVING sum(l.debit - l.credit) <> 0) x`)
	out := map[string]int{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		m.t.Fatal(err)
	}
	return out
}

func (m *market) booked(want map[string]int) {
	m.t.Helper()
	got := m.books()
	for k := range got {
		if got[k] != want[k] {
			m.t.Errorf("%s is %d, want %d", k, got[k], want[k])
		}
	}
	for k := range want {
		if _, ok := got[k]; !ok {
			m.t.Errorf("%s is not booked, want %d", k, want[k])
		}
	}
}

func (m *market) startBooks() {
	m.t.Helper()
	today := clock.Today()
	if _, err := m.c.LedgerUsecase.SetStart(ctx, &today); err != nil {
		m.t.Fatal(err)
	}
	m.books()
}

func TestMarketplaceOrderFromSaleToMoney(t *testing.T) {
	m := openMarket(t)
	m.startBooks()
	if m.conn.CashAccount != "Saldo Shopee" || m.conn.Name != "Toko Simulasi" {
		t.Fatalf("%+v", m.conn)
	}
	no := m.buy("SKU-0", 3, 10)
	m.cells(0, 5000, 3)
	if o := m.order(no); o.Status != entity.MarketToShip || o.StockState != entity.StockReserved || o.TotalAmount.String() != "27000" ||
		o.DiscountAmount.String() != "3000" {
		t.Fatalf("%+v", o)
	}
	m.booked(map[string]int{})

	m.act(no, "pack", "ship")
	m.cells(0, 4997, 0)
	o := m.order(no)
	if o.StockState != entity.StockIssued || o.CogsAmount.String() != "21000" || o.TrackingNo == "" {
		t.Fatalf("%+v", o)
	}
	m.booked(map[string]int{"marketplace_receivable": 27000, "sales_discount": 3000, "sales": -30000, "cogs": 21000, "inventory": -21000})

	m.act(no, "deliver", "complete")
	o = m.order(no)
	// 8 + 4 + 2 percent of 27000.
	if o.SettledAt == nil || o.PayoutAmount.String() != "23220" || o.FeeAmount.String() != "3780" || o.GoodsOpen || o.FeeDetails["commission"].String() != "2160" {
		t.Fatalf("%+v", o)
	}
	done := map[string]int{"wallet": 23220, "marketplace_fee": 3780, "sales_discount": 3000, "sales": -30000, "cogs": 21000, "inventory": -21000}
	m.booked(done)

	// Read again, nothing happens twice.
	if _, err := m.c.MarketplaceUsecase.RefreshOrder(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	m.work()
	m.cells(0, 4997, 0)
	m.booked(done)
	if missing := m.missing(); missing != "" {
		t.Fatal("documents without a journal: ", missing)
	}

	// The reports say the same as the books.
	from := clock.Today()
	p, err := m.c.ReportUsecase.Profit(ctx, &from, &from)
	if err != nil {
		t.Fatal(err)
	}
	if f := p.Now; f.Orders != 1 || f.Goods.String() != "30000" || f.Discount.String() != "3000" || f.COGS.String() != "21000" ||
		f.TotalExpenses().String() != "3780" {
		t.Fatalf("%+v", f)
	}
}

// missing are the documents the ledger forgot.
func (m *market) missing() string {
	m.t.Helper()
	c, err := m.c.LedgerUsecase.CheckClose(ctx)
	if err != nil {
		return ""
	}
	b, _ := json.Marshal(c)
	var v struct{ Missing []any }
	_ = json.Unmarshal(b, &v)
	if len(v.Missing) > 0 {
		return string(b)
	}
	return ""
}

func TestMarketplaceCancelAndReturn(t *testing.T) {
	m := openMarket(t)
	m.startBooks()

	// Before it is sent: the stock is free again, and nothing was sold.
	no := m.buy("SKU-1", 2, 0)
	m.act(no, "ask_cancel")
	if o := m.order(no); o.Status != entity.MarketToShip || !o.CancelRequested || o.StockState != entity.StockReserved {
		t.Fatalf("%+v", o)
	}
	m.act(no, "cancel")
	m.cells(1, 5000, 0)
	m.booked(map[string]int{})

	// Sent and failed: the sale is undone, and the goods are on their way back.
	no = m.buy("SKU-2", 3, 0)
	m.act(no, "pack", "ship", "fail")
	m.cells(2, 4997, 0)
	o := m.order(no)
	if !o.GoodsOpen || !o.PayoutAmount.IsZero() || o.RefundAmount.String() != "30000" {
		t.Fatalf("%+v", o)
	}
	m.booked(map[string]int{"cogs": 21000, "inventory": -21000})
	in := entity.MarketplaceReturnInput{ClientID: utils.NewID(), Lines: []entity.MarketplaceReturnLine{{LineID: o.Lines[0].ID, Qty: 2, Restock: true},
		{LineID: o.Lines[0].ID, Qty: 1}}}
	for range 2 { // Sent twice, taken back once.
		if o, err := m.c.MarketplaceUsecase.ReturnGoods(ctx, m.admin, o.ID, in); err != nil || o.GoodsOpen || len(o.Returns) != 1 {
			t.Fatal(o, err)
		}
	}
	m.cells(2, 4999, 0)
	m.booked(map[string]int{"inventory_write_off": 7000, "inventory": -7000})
	in.ClientID = utils.NewID()
	_, err := m.c.MarketplaceUsecase.ReturnGoods(ctx, m.admin, o.ID, in)
	if code(err) != apperror.MarketplaceNoReturn {
		t.Fatal(err)
	}

	// Arrived and refunded; the buyer keeps the goods.
	no = m.buy("SKU-3", 1, 0)
	m.act(no, "pack", "ship", "deliver", "ask_return", "refund")
	o = m.order(no)
	if !o.GoodsOpen || o.Status != entity.MarketCompleted {
		t.Fatalf("%+v", o)
	}
	if o, err = m.c.MarketplaceUsecase.ReturnGoods(ctx, m.admin, o.ID, entity.MarketplaceReturnInput{ClientID: utils.NewID(), Done: true}); err != nil || o.GoodsOpen {
		t.Fatal(o, err)
	}
	m.booked(map[string]int{"inventory_write_off": 7000, "inventory": -14000, "cogs": 7000})
	from := clock.Today()
	p, err := m.c.ReportUsecase.Profit(ctx, &from, &from)
	if err != nil || !p.Now.NetSales().IsZero() || p.Now.COGS.String() != "7000" || p.Now.StockDifference.String() != "-7000" {
		t.Fatalf("%+v, %v", p.Now, err)
	}
	for _, code := range []string{"sales-summary", "sales-transactions", "sales-by-product", "sales-by-category", "sales-by-hour", "sales-by-method",
		"sales-by-branch", "sales-cancelled", "stock-slow", "expenses", "tax-vat"} {
		channel := entity.ChannelShopee
		if code == "stock-slow" || code == "expenses" || code == "tax-vat" {
			channel = ""
		}
		if _, err := m.c.ReportUsecase.Table(ctx, code, &from, &from, "day", channel, 1, true); err != nil {
			t.Error(code, err)
		}
	}
}

func code(err error) string {
	if ae, ok := err.(*apperror.AppError); ok {
		return ae.BizCode
	}
	return ""
}

func TestMarketplaceHolds(t *testing.T) {
	m := openMarket(t)
	uc := m.c.MarketplaceUsecase

	// A product the store does not know waits until it is mapped, even when sent.
	no := m.buy("SHP-GANTUNGAN", 2, 0)
	if o := m.order(no); o.Hold != entity.HoldUnmapped || o.StockState != entity.StockNone {
		t.Fatalf("%+v", o)
	}
	m.act(no, "pack", "ship", "deliver", "complete")
	l, err := uc.Listings(ctx, entity.MarketplaceListingFilter{Search: "SHP-GANTUNGAN"})
	if err != nil || len(l.Items) != 1 || l.Unmapped != 5 || l.Items[0].Waiting != 1 {
		t.Fatalf("%+v, %v", l, err)
	}
	if _, err := uc.MapListing(ctx, l.Items[0].ID, &m.variants[4], false); err != nil {
		t.Fatal(err)
	}
	m.work()
	o := m.order(no)
	if o.Hold != "" || o.StockState != entity.StockIssued || o.SettledAt == nil || o.PayoutAmount.String() != "25800" {
		t.Fatalf("%+v", o)
	}
	m.cells(4, 4998, 0)
	// A choice made by hand stays after the products are read again.
	if _, err := uc.SyncShop(ctx, m.conn.ID); err != nil {
		t.Fatal(err)
	}
	m.work()
	if l, _ = uc.Listings(ctx, entity.MarketplaceListingFilter{Search: "SHP-GANTUNGAN"}); l.Items[0].VariantID == nil || l.Unmapped != 4 {
		t.Fatalf("%+v", l.Items[0])
	}

	// Too little stock: the order waits, and takes what comes in.
	m.exec("UPDATE stock_balances SET qty_reserved = qty_on_hand WHERE variant_id = ? AND warehouse_id = ?", m.variants[0], m.online)
	no = m.buy("SKU-0", 5, 0)
	if o := m.order(no); o.Hold != entity.HoldStock || !strings.Contains(o.HoldNote, "SKU-0") {
		t.Fatalf("%+v", o)
	}
	m.exec("UPDATE stock_balances SET qty_reserved = 0 WHERE variant_id = ? AND warehouse_id = ?", m.variants[0], m.online)
	m.work()
	if o := m.order(no); o.Hold != "" || o.StockState != entity.StockReserved {
		t.Fatalf("%+v", o)
	}
	m.cells(0, 5000, 5)

	// Disconnected, it holds nothing; connected again, it does.
	if s, err := uc.Disconnect(ctx, m.conn.ID); err != nil || s.Status != entity.MarketDisconnected {
		t.Fatal(s, err)
	}
	m.cells(0, 5000, 0)
	m.work()
	m.cells(0, 5000, 0)
	m.connect()
	m.cells(0, 5000, 5)
}

func TestMarketplaceStock(t *testing.T) {
	m := openMarket(t)
	uc := m.c.MarketplaceUsecase
	m.work()
	if _, _, n := m.listed("SKU-0"); n != 10 {
		t.Fatal("stock was sent without being asked for: ", n)
	}
	if _, err := uc.SaveShop(ctx, m.conn.ID, entity.MarketplaceShopInput{WarehouseID: m.online, CashAccountID: m.conn.CashAccountID,
		PushStock: true, StockBuffer: 2}); err != nil {
		t.Fatal(err)
	}
	m.work()
	for _, sku := range []string{"SKU-0", "SKU-2"} {
		if _, _, n := m.listed(sku); n != 4998 {
			t.Fatal(sku, " has ", n)
		}
	}
	// What is ordered there, or sold elsewhere, goes off it.
	m.buy("SKU-0", 3, 0)
	if _, _, n := m.listed("SKU-0"); n != 4995 {
		t.Fatal(n)
	}
	if err := m.adjust(m.online, 7, entity.ReasonFound); err != nil {
		t.Fatal(err)
	}
	m.work()
	if _, _, n := m.listed("SKU-0"); n != 5002 {
		t.Fatal(n)
	}
	l, err := uc.Listings(ctx, entity.MarketplaceListingFilter{Search: "SKU-0"})
	if err != nil || l.Items[0].Available.String() != "5002" || l.Items[0].Stock == nil || *l.Items[0].Stock != 5002 {
		t.Fatalf("%+v, %v", l.Items, err)
	}
}

func TestMarketplaceConnection(t *testing.T) {
	m := openMarket(t)
	uc := m.c.MarketplaceUsecase

	// Nobody can write to us without the key, or bring a shop without our link.
	hook := m.srv.URL + "/v1/webhooks/shopee"
	body := `{"code":2,"shop_id":700001}`
	send := func(sign string) int {
		req, _ := http.NewRequest(http.MethodPost, hook, strings.NewReader(body))
		req.Header.Set("Authorization", sign)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if b, _ := io.ReadAll(res.Body); res.StatusCode == http.StatusOK && len(b) > 0 {
			t.Error("Shopee wants an empty answer, not ", string(b))
		}
		return res.StatusCode
	}
	if got := send("wrong"); got != http.StatusUnauthorized {
		t.Fatal(got)
	}
	if err := uc.Connected(ctx, usecase.MarketplaceCallback{State: "made up", Code: "x", ShopID: "1"}); code(err) != apperror.Forbidden {
		t.Fatal(err)
	}

	// The tokens are not readable in the database, and renewed in time.
	var token string
	m.get(&token, "SELECT refresh_token FROM marketplace_shops")
	if !strings.HasPrefix(token, "v1:") {
		t.Fatal("not sealed")
	}
	m.exec("UPDATE marketplace_shops SET access_expires_at = now()")
	no := m.buy("SKU-0", 1, 0)
	m.order(no)
	var next string
	m.get(&next, "SELECT refresh_token FROM marketplace_shops")
	if next == token {
		t.Fatal("the token was not renewed")
	}

	// A push that never came is made up for by asking.
	item, model, _ := m.listed("SKU-1")
	no, err := m.sim.Buy(ctx, item, model, 1, true, simulator.Terms{})
	if err != nil {
		t.Fatal(err)
	}
	m.sync(no)
	m.exec("DELETE FROM marketplace_orders WHERE number = ?", no)
	m.exec("UPDATE marketplace_shops SET orders_checked_at = NULL, orders_synced_at = NULL")
	m.work()
	m.order(no)

	// The owner takes the permission back.
	if got := send(shopee.Sign(simulator.PushKey, hook+"|"+body)); got != http.StatusOK {
		t.Fatal(got)
	}
	if list, _ := uc.Shops(ctx); list[0].Status != entity.MarketExpired {
		t.Fatalf("%+v", list[0])
	}
	if _, err := uc.SyncShop(ctx, m.conn.ID); code(err) != apperror.MarketplaceNotConnected {
		t.Fatal(err)
	}

	// Keys: never shown, needed for a real shop, and a new app is a new start.
	m.connect()
	if _, err := uc.SaveApp(ctx, entity.MarketplaceAppInput{Mode: entity.MarketProduction, PartnerID: "2001887"}); code(err) != apperror.ValidationFailed {
		t.Fatal(err)
	}
	secret := "shpk-0123456789abcdef"
	a, err := uc.SaveApp(ctx, entity.MarketplaceAppInput{Mode: entity.MarketProduction, PartnerID: "2001887", PartnerKey: &secret})
	if err != nil || !a.Configured || a.KeyHint != "••••cdef" {
		t.Fatalf("%+v, %v", a, err)
	}
	if list, _ := uc.Shops(ctx); list[0].Status != entity.MarketDisconnected {
		t.Fatalf("%+v", list[0])
	}
	link, err := uc.Connect(ctx, m.admin, usecase.MarketplaceConnect{WarehouseID: m.online})
	if err != nil || !strings.HasPrefix(link, "https://open.shopee.com/auth?") {
		t.Fatal(link, err)
	}
}

// wallet reads the balance again and gives its entries, by kind.
func (m *market) wallet() (*entity.MarketplaceWallet, map[string]entity.MarketplaceWalletEntry) {
	m.t.Helper()
	m.exec("UPDATE marketplace_shops SET wallet_checked_at = NULL")
	m.work()
	w, err := m.c.MarketplaceUsecase.Wallet(ctx, entity.MarketplaceWalletFilter{})
	if err != nil {
		m.t.Fatal(err)
	}
	by := map[string]entity.MarketplaceWalletEntry{}
	for _, e := range w.Items {
		by[e.Kind] = e
	}
	return w, by
}

func (m *market) move(action string, amount int64) {
	m.t.Helper()
	if err := m.sim.Move(ctx, action, amount); err != nil {
		m.t.Fatal(action, err)
	}
}

func TestMarketplaceFeesApart(t *testing.T) {
	m := openMarket(t)
	m.startBooks()
	item, model, _ := m.listed("SKU-0")
	no, err := m.sim.Buy(ctx, item, model, 3, true, simulator.Terms{Affiliate: true, Shipping: 2000})
	if err != nil {
		t.Fatal(err)
	}
	m.sync(no)
	m.act(no, "pack", "ship", "deliver", "complete")
	o := m.order(no)
	// 14 percent of 30000, 5 percent for the affiliate, and the shipping.
	if o.PayoutAmount.String() != "22300" || o.FeeAmount.String() != "7700" || o.FeeDetails["affiliate"].String() != "1500" || o.FeeDetails["shipping"].String() != "2000" {
		t.Fatalf("%+v", o)
	}
	m.booked(map[string]int{"wallet": 22300, "marketplace_fee": 4200, "marketplace_affiliate": 1500, "marketplace_shipping": 2000, "sales": -30000,
		"cogs": 21000, "inventory": -21000})
	from := clock.Today()
	p, err := m.c.ReportUsecase.Profit(ctx, &from, &from)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range p.Now.Expenses {
		got[e.SystemKey] = e.Amount.String()
	}
	if len(got) != 3 || got["marketplace_fee"] != "4200" || got["marketplace_affiliate"] != "1500" || got["marketplace_shipping"] != "2000" {
		t.Fatal(got)
	}
}

func TestMarketplaceWallet(t *testing.T) {
	m := openMarket(t)
	m.startBooks()
	uc := m.c.MarketplaceUsecase
	same := func(when string, w *entity.MarketplaceWallet) {
		t.Helper()
		if a := w.Accounts; len(a) != 1 || a[0].Error != "" || a[0].Theirs == nil || !a[0].Theirs.Equal(a[0].Balance) {
			t.Fatalf("%s: %+v", when, a)
		}
	}
	m.act(m.buy("SKU-0", 3, 0), "pack", "ship", "deliver", "complete")
	m.move("ads", 5000)
	m.move("affiliate", 300)
	m.move("penalty", 1000)
	w, by := m.wallet()
	// The payout is in the order's settlement; the rest books itself.
	if len(w.Items) != 4 || w.Open != 0 || by["order"].State != entity.WalletMatched || by["order"].OrderID == "" || by["ads"].State != entity.WalletBooked ||
		by["ads"].CashNumber == "" || by["ads"].BookedAs != "Iklan & Promosi" {
		t.Fatalf("%+v", w)
	}
	same("booked", w)
	if again, _ := m.wallet(); len(again.Items) != 4 || !again.Accounts[0].Balance.Equal(w.Accounts[0].Balance) {
		t.Fatalf("read again, it is booked again: %+v", again)
	}
	from := clock.Today()
	p, err := m.c.ReportUsecase.Profit(ctx, &from, &from)
	if err != nil || p.Now.TotalExpenses().String() != "10500" {
		t.Fatalf("%+v, %v", p.Now, err)
	}
	m.booked(map[string]int{"wallet": 25800, "marketplace_fee": 4200, "sales": -30000, "cogs": 21000, "inventory": -21000})
	if missing := m.missing(); missing != "" {
		t.Fatal("documents without a journal: ", missing)
	}

	// Money that came adds to the books too; what nobody knows waits.
	m.move("bonus", 700)
	m.move("loan", 2000)
	m.move("withdraw", 10000)
	w, by = m.wallet()
	if w.Open != 2 || by["other"].State != entity.WalletOpen || by["other"].Amount.String() != "-2000" || by["withdrawal"].State != entity.WalletOpen {
		t.Fatalf("%+v", w)
	}
	if e, err := uc.IgnoreWallet(ctx, by["other"].ID); err != nil || e.State != entity.WalletIgnored {
		t.Fatal(e, err)
	}
	if _, err := uc.BookWallet(ctx, m.admin, by["other"].ID, entity.MarketplaceWalletBooking{Type: entity.CashTxOtherIncome}); code(err) != apperror.ValidationFailed {
		t.Fatal("money that left is no income: ", err)
	}
	var other string
	m.get(&other, "SELECT id FROM expense_categories WHERE system_key = 'other'")
	in := entity.MarketplaceWalletBooking{Type: entity.CashTxExpense, ExpenseCategoryID: other}
	e, err := uc.BookWallet(ctx, m.admin, by["other"].ID, in)
	if err != nil || e.State != entity.WalletBooked {
		t.Fatal(e, err)
	}
	if _, err := uc.BookWallet(ctx, m.admin, e.ID, in); code(err) != apperror.MarketplaceEntryBooked {
		t.Fatal("booked twice: ", err)
	}
	// Voided in the cash book, it waits again and is left to staff.
	if _, err := m.c.FinanceUsecase.VoidTransaction(ctx, m.admin, *e.CashTransactionID, "salah kategori"); err != nil {
		t.Fatal(err)
	}
	if w, by = m.wallet(); w.Open != 2 || by["other"].State != entity.WalletOpen {
		t.Fatalf("%+v", w)
	}
	if _, err := uc.BookWallet(ctx, m.admin, e.ID, in); err != nil {
		t.Fatal(err)
	}

	// With a bank account, withdrawals arrive there, and come back when refused.
	bank, err := m.c.CashUsecase.SaveAccount(ctx, m.admin, "", entity.CashAccountInput{Code: "BANKMKT", Name: "Bank Toko", Type: entity.CashTypeBank})
	if err != nil {
		t.Fatal(err)
	}
	set := entity.MarketplaceShopInput{WarehouseID: m.online, CashAccountID: m.conn.CashAccountID, BankAccountID: m.conn.CashAccountID}
	if _, err := uc.SaveShop(ctx, m.conn.ID, set); code(err) != apperror.ValidationFailed {
		t.Fatal(err)
	}
	set.BankAccountID = bank.ID
	if s, err := uc.SaveShop(ctx, m.conn.ID, set); err != nil || s.BankAccount != "Bank Toko" {
		t.Fatal(s, err)
	}
	held := func(want int) {
		t.Helper()
		var got int
		m.get(&got, "SELECT balance::int FROM cash_accounts WHERE id = ?", bank.ID)
		if got != want {
			t.Fatalf("the bank has %d, want %d", got, want)
		}
	}
	w, by = m.wallet()
	if w.Open != 0 || by["withdrawal"].BookedAs != "Bank Toko" {
		t.Fatalf("%+v", w)
	}
	held(10000)
	same("withdrawn", w)
	m.move("withdraw_cancel", 0)
	w, by = m.wallet()
	if w.Open != 0 || by["withdrawal"].State != entity.WalletMatched || by["withdrawal_cancelled"].State != entity.WalletMatched {
		t.Fatalf("%+v", w)
	}
	held(0)
	same("cancelled", w)
	// Withdrawn and cancelled before anybody looked.
	m.move("withdraw", 4000)
	m.move("withdraw_cancel", 0)
	w, _ = m.wallet()
	held(0)
	same("both at once", w)

	// A category switched off keeps it waiting, and says why.
	m.exec("UPDATE expense_categories SET is_active = false WHERE system_key = 'ads'")
	m.move("ads", 900)
	if w, by = m.wallet(); w.Open != 1 || by["ads"].ID == "" {
		t.Fatalf("%+v", w)
	}
	if w.Items[0].Problem != apperror.ValidationFailed {
		t.Fatalf("%+v", w.Items[0])
	}
	m.exec("UPDATE expense_categories SET is_active = true WHERE system_key = 'ads'")
	w, _ = m.wallet()
	same("at the end", w)
}
