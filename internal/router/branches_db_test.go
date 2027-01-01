package router

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/utils"
)

// shopper calls the public API: the data and the error code.
func (s *site) shopper(method, path, cart string, body any) (any, string) {
	s.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, s.url+"/v1"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if cart != "" {
		req.Header.Set("X-Cart-Token", cart)
	}
	req.Header.Set("Idempotency-Key", utils.NewID())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out struct {
		Data  any
		Error struct{ Code string }
	}
	_ = json.Unmarshal(raw, &out)
	return out.Data, out.Error.Code
}

// at walks into decoded JSON by keys and indexes.
func at(v any, path ...any) any {
	for _, p := range path {
		switch p := p.(type) {
		case string:
			m, _ := v.(obj)
			v = m[p]
		case int:
			l, _ := v.([]any)
			if p >= len(l) {
				return nil
			}
			v = l[p]
		}
	}
	return v
}

func str(v any, path ...any) string { s, _ := at(v, path...).(string); return s }

func list(v any, path ...any) []any { l, _ := at(v, path...).([]any); return l }

// The way a second branch starts, a cart that needs both, and what an admin of
// one branch gets to see of the other: nothing (RFC 0027).
func TestTwoBranches(t *testing.T) {
	s := openSite(t)
	owner := s.signIn(ownerEmail)
	hq := s.hq()
	owner.upload("/categories/import", "name\nDapur\n")
	if r, code := owner.upload("/products/import", "sku;name;category;price;weight_gram;status\nA-1;Panci;Dapur;50000;200;active\nB-1;Wajan;Dapur;30000;300;active\n"); code != "" || r.Failed > 0 {
		t.Fatal(code, r.states())
	}
	sku := map[string]string{}
	for _, k := range []string{"A-1", "B-1"} {
		var id string
		s.db.Raw("SELECT id FROM product_variants WHERE sku = ?", k).Scan(&id)
		sku[k] = id
	}

	// A new branch is off until it can ship.
	bdg := str(owner.ok("POST", "/branches", obj{"code": "bdg", "name": "Cabang Bandung"}), "id")
	owner.refused("BRANCH_NOT_READY", "PUT", "/branches/"+bdg+"/active", obj{"is_active": true})
	// It starts with a cash account of its own, that stays as it is.
	var till any
	for _, a := range list(owner.ok("GET", "/cash-accounts", nil)) {
		if str(a, "branch_id") == bdg {
			till = a
		}
	}
	if system, _ := at(till, "is_system").(bool); !system || str(till, "code") != "KAS-BDG" || str(till, "name") != "Kas Cabang Bandung" {
		t.Fatalf("the new branch's cash account = %v", till)
	}
	owner.refused("CASH_ACCOUNT_IN_USE", "PUT", "/cash-accounts/"+str(till, "id")+"/active", obj{"is_active": false})
	for _, c := range []obj{{"code": "LAIN"}, {"type": "bank"}, {"branch_id": hq}} {
		in := obj{"code": "KAS-BDG", "name": "Kas Bandung", "type": "cash", "branch_id": bdg}
		for k, v := range c {
			in[k] = v
		}
		owner.refused("VALIDATION_FAILED", "PUT", "/cash-accounts/"+str(till, "id"), in)
	}
	owner.ok("PUT", "/cash-accounts/"+str(till, "id"), obj{"code": "KAS-BDG", "name": "Laci Bandung", "type": "cash", "branch_id": bdg})
	// The code is somebody else's already: the next one free.
	owner.ok("POST", "/cash-accounts", obj{"code": "KAS-SBY", "name": "Kas Lain", "type": "cash", "branch_id": hq})
	sby := str(owner.ok("POST", "/branches", obj{"code": "SBY", "name": "Surabaya"}), "id")
	var code string
	s.db.Raw("SELECT code FROM cash_accounts WHERE branch_id = ? AND is_system", sby).Scan(&code)
	if code != "KAS-SBY-2" {
		t.Errorf("code = %q when KAS-SBY is taken", code)
	}
	var village, postal string
	if err := s.db.Raw("SELECT code, postal_code FROM regions WHERE code LIKE '32.73.%' AND level = 4 AND postal_code IS NOT NULL ORDER BY code LIMIT 1").
		Row().Scan(&village, &postal); err != nil {
		t.Fatal(err)
	}
	shipping := func(branch, village, postal string, lat, lng float64) {
		owner.ok("PUT", "/branches/"+branch+"/shipping", obj{
			"origin": obj{"contact_name": "Toko", "phone": "0221234567", "address_line": "Jl. Toko 1", "region_code": village,
				"postal_code": postal, "latitude": lat, "longitude": lng},
			"store_courier": obj{"enabled": true, "name": "Kurir Toko", "zones": []obj{{"region_code": "32", "price": "5000", "etd": "Hari ini"}},
				"cod": obj{"enabled": true, "guest_allowed": true}},
			"pickup": obj{"enabled": true, "name": "Toko", "address": "Jl. Toko 1"}})
	}
	shipping(bdg, village, postal, -6.9, 107.6)
	var jv, jp string
	if err := s.db.Raw("SELECT code, postal_code FROM regions WHERE code LIKE '31.71.%' AND level = 4 AND postal_code IS NOT NULL ORDER BY code LIMIT 1").
		Row().Scan(&jv, &jp); err != nil {
		t.Fatal(err)
	}
	shipping(hq, jv, jp, -6.2, 106.8)
	owner.refused("BRANCH_NOT_READY", "PUT", "/branches/"+bdg+"/active", obj{"is_active": true})
	whB := str(owner.ok("POST", "/warehouses", obj{"branch_id": bdg, "code": "BDG", "name": "Gudang Bandung"}), "id")

	// One branch open: nothing about branches in the store.
	page, _ := s.shopper("GET", "/products", "", nil)
	if n := len(list(page, "list", 0, "places")); n != 0 {
		t.Errorf("%d places with one branch", n)
	}
	if b := owner.ok("PUT", "/branches/"+bdg+"/active", obj{"is_active": true}); str(b, "city") != "Bandung" {
		t.Errorf("city = %q", str(b, "city"))
	}

	var whA string
	s.db.Raw("SELECT id FROM warehouses WHERE is_online AND branch_id = ?", hq).Scan(&whA)
	stock := func(wh, variant, qty string) string {
		id := str(owner.ok("POST", "/stock-adjustments", obj{"warehouse_id": wh, "notes": "Stok awal",
			"lines": []obj{{"variant_id": variant, "qty": qty, "reason": "opening", "unit_cost": "10000"}}}), "id")
		owner.ok("POST", "/stock-adjustments/"+id+"/post", obj{})
		return id
	}
	adjA := stock(whA, sku["A-1"], "10")
	stock(whB, sku["B-1"], "10")

	places := map[string]string{}
	page, _ = s.shopper("GET", "/products", "", nil)
	for _, p := range list(page, "list") {
		b, _ := json.Marshal(at(p, "places"))
		places[str(p, "name")] = string(b)
		one, _ := s.shopper("GET", "/products/slug/"+str(p, "slug"), "", nil)
		if v, _ := json.Marshal(at(one, "variants", 0, "places")); string(v) != string(b) {
			t.Errorf("%s: %s on its page, %s on its card", str(p, "name"), v, b)
		}
	}
	if !strings.Contains(places["Panci"], "Jakarta") || places["Wajan"] != `["Bandung"]` {
		t.Errorf("places = %v", places)
	}

	// buy orders one of each variant, delivered by the stores' own couriers.
	buy := func(method string, variants ...string) []string {
		t.Helper()
		var cart string
		var view any
		for _, v := range variants {
			var code string
			if view, code = s.shopper("POST", "/carts/current/items", cart, obj{"variant_id": v, "quantity": 1}); code != "" {
				t.Fatal(code)
			}
			if tok := str(view, "token"); tok != "" {
				cart = tok
			}
		}
		if n := len(list(view, "groups")); n != len(variants) {
			t.Fatalf("%d groups in a cart of %d", n, len(variants))
		}
		to := obj{"recipient_name": "Siti", "phone": "081234567890", "address_line": "Jl. A 1", "region_code": village, "postal_code": postal,
			"latitude": -6.9, "longitude": 107.6}
		q, code := s.shopper("POST", "/checkout/quote", cart, obj{"address": to})
		if code != "" || len(list(q, "groups")) != len(variants) {
			t.Fatalf("quote: %s %v", code, q)
		}
		ship := []obj{}
		total := ""
		for _, g := range list(q, "groups") {
			for _, o := range list(g, "options") {
				if str(o, "kind") == "store" {
					ship = append(ship, obj{"branch_id": str(g, "branch", "id"), "courier_code": str(o, "courier_code"), "service_code": str(o, "service_code")})
				}
			}
		}
		if q, code = s.shopper("POST", "/checkout/quote", cart, obj{"address": to, "shipments": ship}); code != "" {
			t.Fatal(code)
		}
		for _, o := range list(q, "groups", 0, "options") {
			if at(o, "selected") == true {
				total = str(o, "pricing", "total")
			}
		}
		placed, code := s.shopper("POST", "/checkout/orders", cart, obj{"contact_name": "Siti", "email": "siti@mail.id", "phone": "081234567890",
			"address": to, "shipments": ship, "expected_total": total, "payment_method": method})
		if code != "" {
			t.Fatalf("place: %s", code)
		}
		o := at(placed, "order")
		nos := []string{str(o, "order_no")}
		for _, x := range list(o, "bill", "orders") {
			nos = append(nos, str(x, "order_no"))
		}
		return nos
	}
	// Two at the door: each is paid by itself, so both can be packed.
	both := buy(entity.PaymentCOD, sku["A-1"], sku["B-1"])
	if len(both) != 2 {
		t.Fatalf("orders = %v", both)
	}
	var orderA, orderB string
	s.db.Raw("SELECT order_no FROM orders WHERE branch_id = ?", hq).Scan(&orderA)
	s.db.Raw("SELECT order_no FROM orders WHERE branch_id = ?", bdg).Scan(&orderB)
	if orderA == "" || orderB == "" {
		t.Fatal("not one order per branch")
	}

	// Jakarta's papers, one of each kind.
	today := "Rahasia Jakarta"
	supplier := str(owner.ok("POST", "/suppliers", obj{"name": "PT Pemasok"}), "id")
	line := obj{"variant_id": sku["A-1"], "qty": "2", "unit_price": "10000"}
	purchase := func(wh string, variant string) string {
		l := obj{"variant_id": variant, "qty": "2", "unit_price": "10000"}
		id := str(owner.ok("POST", "/purchases", obj{"supplier_id": supplier, "warehouse_id": wh, "payment_type": "credit", "notes": today,
			"supplier_invoice_no": "INV-" + utils.NewID()[:8], "lines": []obj{l}}), "id")
		owner.ok("POST", "/purchases/"+id+"/post", obj{})
		return id
	}
	buyA := purchase(whA, sku["A-1"])
	buyB := purchase(whB, sku["B-1"])
	kasA := str(owner.ok("POST", "/cash-accounts", obj{"branch_id": hq, "code": "KASJKT", "name": "Kas Jakarta", "type": "cash", "opening_balance": "900000"}), "id")
	kasB := str(owner.ok("POST", "/cash-accounts", obj{"branch_id": bdg, "code": "KASBDG", "name": "Kas Bandung", "type": "cash", "opening_balance": "500000"}), "id")
	payA := str(owner.ok("POST", "/supplier-payments", obj{"client_id": utils.NewID(), "supplier_id": supplier, "method": "cash", "amount": "5000",
		"cash_account_id": kasA, "allocations": []obj{{"purchase_id": buyA, "amount": "5000"}}}), "id")
	var expense string
	s.db.Raw("SELECT id FROM expense_categories WHERE is_active LIMIT 1").Scan(&expense)
	spend := func(account, amount string) string {
		return str(owner.ok("POST", "/cash-transactions", obj{"client_id": utils.NewID(), "type": "expense", "cash_account_id": account,
			"expense_category_id": expense, "amount": amount, "description": today}), "id")
	}
	costA := spend(kasA, "70000")
	spend(kasB, "30000")
	returnA := str(owner.ok("POST", "/purchase-returns", obj{"supplier_id": supplier, "warehouse_id": whA, "purchase_id": buyA,
		"settlement": "reduce_debt", "lines": []obj{{"variant_id": sku["A-1"], "qty": "1"}}}), "id")
	countA := str(owner.ok("POST", "/stock-opnames", obj{"warehouse_id": whA, "scope": "all"}), "id")
	whA2 := str(owner.ok("POST", "/warehouses", obj{"branch_id": hq, "code": "JKT2", "name": "Gudang Dua"}), "id")
	moveA := str(owner.ok("POST", "/stock-transfers", obj{"source_warehouse_id": whA, "dest_warehouse_id": whA2, "lines": []obj{{"variant_id": sku["A-1"], "qty": "1"}}}), "id")
	driver := func(email, branch string) string {
		id := owner.add(email, s.role("courier"))
		owner.ok("POST", "/drivers", obj{"user_id": id, "phone": "081234567890", "vehicle": "motorcycle", "branch_id": branch})
		return id
	}
	budi, amrul := driver("budi@toko.id", hq), driver("amrul@toko.id", bdg)
	owner.ok("POST", "/orders/"+orderA+"/process", obj{})
	owner.ok("POST", "/orders/"+orderB+"/process", obj{})
	owner.refused("BRANCH_MISMATCH", "POST", "/delivery-trips", obj{"driver_id": budi, "order_nos": []string{orderB}})
	owner.refused("BRANCH_MISMATCH", "POST", "/delivery-trips", obj{"driver_id": budi, "order_nos": []string{orderA, orderB}})
	tripA := str(owner.ok("POST", "/delivery-trips", obj{"driver_id": budi, "order_nos": []string{orderA}}), "id")
	owner.refused("BRANCH_MISMATCH", "POST", "/delivery-trips/"+tripA+"/orders", obj{"order_no": orderB})
	owner.ok("POST", "/delivery-trips", obj{"driver_id": amrul, "order_nos": []string{orderB}})

	// Somebody who may do everything, in Bandung only.
	perms := entity.AllPermissions()
	role := str(owner.ok("POST", "/roles", obj{"name": "Kepala Cabang", "permissions": perms}), "id")
	owner.ok("POST", "/users", obj{"name": "Kepala Bandung", "email": "bandung@toko.id", "role_id": role, "is_active": true, "password": pass, "branch_ids": []string{bdg}})
	head := s.signIn("bandung@toko.id")

	secret := map[string]string{"/orders/:order_no": orderA, "/delivery-trips/:id": tripA, "/drivers/:id": budi, "/warehouses/:id": whA, "/stock-adjustments/:id": adjA,
		"/stock-transfers/:id": moveA, "/stock-opnames/:id": countA, "/purchases/:id": buyA, "/purchase-returns/:id": returnA, "/supplier-payments/:id": payA,
		"/cash-accounts/:id": kasA, "/cash-transactions/:id": costA, "/branches/:id": hq}
	var numbers []string
	s.db.Raw(`SELECT number FROM purchases WHERE id = ? UNION SELECT number FROM supplier_payments WHERE id = ? UNION SELECT number FROM stock_adjustments WHERE id = ?
		UNION SELECT number FROM cash_transactions WHERE id = ?`, buyA, payA, adjA, costA).Scan(&numbers)
	words := append(numbers, "Kas Jakarta", "Gudang Dua")
	for _, id := range secret {
		if id != hq {
			words = append(words, id)
		}
	}
	// What the smallest valid write to a document is, so the refusal is about whose it is.
	bodies := map[string]obj{
		"PUT /warehouses/:id":                            {"code": "X", "name": "X"},
		"PUT /purchases/:id":                             {"warehouse_id": whB, "payment_type": "cash", "lines": []obj{line}},
		"PUT /purchase-returns/:id":                      {"supplier_id": supplier, "warehouse_id": whB, "settlement": "replacement", "lines": []obj{{"variant_id": sku["B-1"], "qty": "1"}}},
		"PUT /stock-adjustments/:id":                     {"warehouse_id": whB, "lines": []obj{{"variant_id": sku["B-1"], "qty": "1", "reason": "found"}}},
		"PUT /stock-transfers/:id":                       {"source_warehouse_id": whB, "dest_warehouse_id": whA, "lines": []obj{{"variant_id": sku["B-1"], "qty": "1"}}},
		"POST /purchases/:id/void":                       {"reason": "coba"},
		"POST /supplier-payments/:id/void":               {"reason": "coba"},
		"POST /cash-transactions/:id/void":               {"reason": "coba"},
		"PUT /cash-accounts/:id":                         {"code": "X", "name": "X", "type": "cash", "branch_id": bdg},
		"PUT /drivers/:id":                               {"phone": "081234567890", "vehicle": "car", "is_active": true},
		"PUT /delivery-trips/:id":                        {"driver_id": amrul, "order_nos": []string{orderB}},
		"POST /delivery-trips/:id/orders":                {"order_no": orderB},
		"POST /delivery-trips/:id/deposit":               {"client_id": "x", "cash_account_id": kasB, "amount": "1"},
		"PUT /delivery-trips/:id/stops/:stop_id/pin":     {"latitude": -6.9, "longitude": 107.6},
		"POST /delivery-trips/:id/stops/:stop_id/arrive": {"receiver_name": "X"},
		"POST /delivery-trips/:id/stops/:stop_id/fail":   {"reason": "not_home"},
		"POST /orders/:order_no/ship":                    {"tracking_no": "X1", "courier_code": "jne"},
		"PUT /orders/:order_no/shipment":                 {"tracking_no": "X1", "courier_code": "jne"},
		"POST /orders/:order_no/shipment/events":         {"status": "picked_up", "description": "x"},
		"POST /orders/:order_no/cancel":                  {"reason": "coba saja"},
		"POST /orders/:order_no/courier/cancel":          {"reason": "coba saja"},
		"POST /orders/:order_no/cancel-request/reject":   {"reason": "coba saja"},
		"POST /orders/:order_no/transfer/reject":         {"reason": "coba saja"},
		"POST /orders/:order_no/refund-done":             {"client_id": "x", "via": "account", "cash_account_id": kasB},
		"PUT /orders/:order_no/refund-account":           {"bank_code": "014", "account_number": "1234567890", "account_name": "Siti"},
		"POST /orders/:order_no/refund-account/reject":   {"reason": "coba saja"},
		"PUT /branches/:id":                              {"code": "X", "name": "X"},
		"POST /stock-opnames/:id/counts":                 {"items": []obj{{"variant_id": sku["B-1"], "qty": "1"}}, "lines": []obj{{"variant_id": sku["B-1"], "qty": "1"}}},
	}
	from, to := clock.Today().AddDate(0, 0, -30).Format(time.DateOnly), clock.Today().Format(time.DateOnly)
	tried := 0
	for key, access := range adminAccess() {
		method, path, _ := strings.Cut(key, " "+adminPath)
		prefix := ""
		for p := range secret {
			if path == p || strings.HasPrefix(path, p+"/") {
				prefix = p
			}
		}
		switch {
		case strings.HasSuffix(path, "/position"):
			// Answers by the driver, who only has their own trip.
		case prefix != "":
			real := strings.Replace(path, prefix, prefix[:strings.Index(prefix, ":")]+secret[prefix], 1)
			real = strings.NewReplacer(":stop_id", utils.NewID(), ":id", utils.NewID()).Replace(real)
			if strings.Contains(path, "/import") && method == "POST" {
				if _, code := head.upload(real, "sku;qty\nB-1;1\n"); !strings.Contains(code, "NOT_FOUND") && code != "FORBIDDEN" {
					t.Errorf("%s: %q", key, code)
				}
				tried++
				continue
			}
			body := bodies[method+" "+path]
			if body == nil {
				body = obj{}
			}
			status, data, code := head.call(method, real, body)
			if status != http.StatusNotFound && status != http.StatusForbidden {
				raw, _ := json.Marshal(data)
				t.Errorf("%s of Jakarta = %d %s %.200s", key, status, code, raw)
			}
			tried++
		case method == http.MethodGet && !strings.Contains(path, ":") && path != "/orders/events" && !strings.HasSuffix(path, "/import"):
			status, data, code := head.call(method, path+"?from="+from+"&to="+to+"&q=", nil)
			if status >= 500 {
				t.Errorf("%s = %d %s", key, status, code)
			}
			raw, _ := json.Marshal(data)
			for _, w := range words {
				if w != "" && bytes.Contains(raw, []byte(w)) {
					t.Errorf("%s tells Bandung about %q", key, w)
				}
			}
			if access.Company && status != http.StatusForbidden {
				t.Errorf("%s belongs to the company but answers %d", key, status)
			}
			tried++
		}
	}
	if tried < 120 {
		t.Errorf("only %d routes tried", tried)
	}
	// Choosing the other branch is no way in either.
	if status, data, _ := head.call("GET", "/orders?branch="+hq, nil); status == http.StatusOK && len(list(data, "list")) > 0 {
		t.Errorf("orders of a branch out of reach: %v", data)
	}
	// Their own work is all there.
	head.ok("GET", "/orders/"+orderB, nil)
	head.ok("GET", "/purchases/"+buyB, nil)
	head.ok("GET", "/cash-accounts/"+kasB+"/entries", nil)
	if n := len(list(head.ok("GET", "/orders", nil), "list")); n != 1 {
		t.Errorf("Bandung lists %d orders", n)
	}

	// Reports: the branches and what is the company's own add up to all.
	paid := buy("SANDBOX_QRIS", sku["A-1"], sku["B-1"])
	s.payAll(paid[0])
	for _, code := range []string{"sales-summary", "sales-transactions", "sales-by-product", "sales-by-category", "sales-by-hour", "sales-by-method", "sales-by-courier",
		"sales-by-region", "payments", "cash-flow", "expenses", "stock-as-of", "purchases-by-product", "customers-retention", "loyalty-tiers", "top-customers",
		"sales-by-branch", "sales-by-seller", "sales-by-buyer", "sales-discounts", "sales-returns", "deliveries-by-driver", "refunds", "receivable-payments",
		"stock-adjustments", "purchases-transactions", "purchases-returns", "purchases-payments"} {
		path := "/reports/tables/" + code + "?from=" + from + "&to=" + to
		if code == "stock-as-of" {
			path = "/reports/tables/" + code
		}
		status, all, errCode := owner.call("GET", path, nil)
		if status != http.StatusOK {
			t.Errorf("%s = %d %s", code, status, errCode)
			continue
		}
		if at(all, "branched") != true {
			head.refused("FORBIDDEN", "GET", path, nil)
			continue
		}
		sep := "&"
		if !strings.Contains(path, "?") {
			sep = "?"
		}
		a, b := owner.ok("GET", path+sep+"branch="+hq, nil), owner.ok("GET", path+sep+"branch="+bdg, nil)
		mine := head.ok("GET", path, nil)
		totals, _ := at(all, "totals").(obj)
		for k := range totals {
			num := func(v any) decimal.Decimal { d, _ := decimal.NewFromString(str(v, "totals", k)); return d }
			// One buyer, or one payment, may be for both.
			if sum := num(a).Add(num(b)); !sum.Equal(num(all)) && !slices.Contains([]string{"sales-by-method payments", "customers-retention new_buyers"}, code+" "+k) {
				t.Errorf("%s %s: %s + %s is not %s", code, k, num(a), num(b), num(all))
			}
			if !num(mine).Equal(num(b)) {
				t.Errorf("%s %s: Bandung's admin sees %s, the owner %s", code, k, num(mine), num(b))
			}
		}
	}
	for _, p := range []string{"/reports/sales", "/reports/profit", "/reports/stock-value", "/reports/purchases", "/reports/payable-aging"} {
		head.ok("GET", p+"?from="+from+"&to="+to, nil)
	}
	head.refused("FORBIDDEN", "GET", "/reports/gateway-fees?from="+from+"&to="+to, nil)

	// It cannot close with work left, and the head office never.
	owner.refused("BRANCH_IN_USE", "PUT", "/branches/"+bdg+"/active", obj{"is_active": false})
	owner.refused("BRANCH_IN_USE", "PUT", "/branches/"+hq+"/active", obj{"is_active": false})

	// The stock list says where the stock is, as far as the user reaches.
	stock(whB, sku["A-1"], "4")
	where := func(u *user, query string) string {
		t.Helper()
		for _, r := range list(u.ok("GET", "/stock?search=A-1"+query, nil), "list") {
			if str(r, "sku") != "A-1" {
				continue
			}
			out, sum := []string{}, 0.0
			for _, b := range list(r, "branches") {
				out = append(out, str(b, "branch_id"))
				n, _ := strconv.ParseFloat(str(b, "available"), 64)
				sum += n
			}
			if n, _ := strconv.ParseFloat(str(r, "available"), 64); n != sum {
				t.Errorf("stock%s: %v in all, %v in branches", query, n, sum)
			}
			return strings.Join(out, ",")
		}
		t.Errorf("stock%s: A-1 not listed", query)
		return ""
	}
	if got := where(owner, ""); got != hq+","+bdg {
		t.Errorf("stock in %s", got)
	}
	if got := where(owner, "&warehouse_id="+whA); got != hq {
		t.Errorf("stock of a Jakarta warehouse in %s", got)
	}
	if got := where(head, ""); got != bdg {
		t.Errorf("Bandung sees stock in %s", got)
	}

	// Every list names the branch of its rows.
	for _, path := range []string{"/stock-adjustments", "/stock-opnames", "/stock-transfers", "/stock-movements", "/purchases", "/purchase-returns",
		"/payables", "/supplier-payments", "/cash-transactions", "/warehouses"} {
		rows, ok := owner.ok("GET", path, nil).([]any)
		if !ok {
			rows = list(owner.ok("GET", path, nil), "list")
		}
		if !slices.ContainsFunc(rows, func(r any) bool { b, _ := at(r, "branch").(string); return b != "" }) {
			t.Errorf("%s names no branch in %d rows", path, len(rows))
		}
	}

	// Users: whoever works in the branch, also those of every branch.
	people := func(query string) string {
		t.Helper()
		out := []string{}
		for _, u := range list(owner.ok("GET", "/users?limit=100"+query, nil), "list") {
			if e := str(u, "email"); e == ownerEmail || e == "bandung@toko.id" {
				out = append(out, e)
			}
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	reach := []string{ownerEmail, "bandung@toko.id"}
	slices.Sort(reach)
	for query, want := range map[string]string{"": strings.Join(reach, ","), "&branch=" + bdg: strings.Join(reach, ","), "&branch=" + hq: ownerEmail} {
		if got := people(query); got != want {
			t.Errorf("users%s = %s, want %s", query, got, want)
		}
	}

	// Journals: those with a line of the branch.
	owner.ok("PUT", "/ledger/start", obj{"start_date": to})
	account := func(code string) string {
		var id string
		s.db.Raw("SELECT id FROM ledger_accounts WHERE code = ?", code).Scan(&id)
		return id
	}
	journal := func(from, to string) string {
		return str(owner.ok("POST", "/ledger/journals", obj{"client_id": utils.NewID(), "entry_date": clock.Today().Format(time.DateOnly), "description": "Pindah biaya",
			"lines": []obj{{"account_id": account("6-1006"), "debit": "1000", "branch_id": from}, {"account_id": account("7-1001"), "credit": "1000", "branch_id": to}}}), "id")
	}
	inA, inB, shared, company := journal(hq, hq), journal(bdg, bdg), journal(hq, bdg), journal("", "")
	names := map[string]string{inA: "A", inB: "B", shared: "A+B", company: "company"}
	for query, want := range map[string]string{"": "A,A+B,B,company", "&branch=" + hq: "A,A+B", "&branch=" + bdg: "A+B,B"} {
		out := []string{}
		for _, j := range list(owner.ok("GET", "/ledger/journals?limit=100"+query, nil), "list") {
			if n := names[str(j, "id")]; n != "" {
				out = append(out, n)
			}
		}
		slices.Sort(out)
		if got := strings.Join(out, ","); got != want {
			t.Errorf("journals%s = %s, want %s", query, got, want)
		}
	}

	// A cash purchase pays itself, from a till or a shared account, for the branch of its warehouse.
	bank := str(owner.ok("POST", "/cash-accounts", obj{"code": "BANKX", "name": "Bank Bersama", "type": "bank", "opening_balance": "100000"}), "id")
	for _, account := range []string{kasB, bank} {
		id := str(owner.ok("POST", "/purchases", obj{"supplier_id": supplier, "warehouse_id": whB, "payment_type": "cash", "cash_account_id": account,
			"lines": []obj{{"variant_id": sku["B-1"], "qty": "1", "unit_price": "1000"}}}), "id")
		owner.ok("POST", "/purchases/"+id+"/post", obj{})
		var of string
		s.db.Raw("SELECT p.branch_id FROM supplier_payments p JOIN supplier_payment_allocations a ON a.supplier_payment_id = p.id WHERE a.purchase_id = ?", id).Scan(&of)
		if of != bdg {
			t.Fatalf("a cash purchase of %s was paid for branch %q", bdg, of)
		}
	}

	// A payment for a branch only settles what that branch owes, also when an older debt is another's.
	for i, wh := range []string{whA, whB} {
		id := str(owner.ok("POST", "/purchases", obj{"supplier_id": supplier, "warehouse_id": wh, "payment_type": "credit",
			"due_date": clock.Today().AddDate(0, 0, i).Format(time.DateOnly), "lines": []obj{{"variant_id": sku["B-1"], "qty": "1", "unit_price": "3000"}}}), "id")
		owner.ok("POST", "/purchases/"+id+"/post", obj{})
	}
	var debt string
	s.db.Raw("SELECT sum(total_amount - paid_amount)::bigint FROM purchases WHERE supplier_id = ? AND branch_id = ? AND status = 'posted'", supplier, bdg).Scan(&debt)
	pay := func(amount string) obj {
		return obj{"client_id": utils.NewID(), "supplier_id": supplier, "branch_id": bdg, "method": "transfer", "amount": amount, "cash_account_id": bank}
	}
	owner.refused("PAYMENT_EXCEEDS_DEBT", "POST", "/supplier-payments", pay("90000"))
	settled := str(owner.ok("POST", "/supplier-payments", pay(debt)), "id")
	var whose []string
	s.db.Raw("SELECT DISTINCT p.branch_id::text FROM supplier_payment_allocations a JOIN purchases p ON p.id = a.purchase_id WHERE a.supplier_payment_id = ?", settled).Scan(&whose)
	if len(whose) != 1 || whose[0] != bdg {
		t.Errorf("a payment for %s settled purchases of %v", bdg, whose)
	}
}

// payAll pays the bill of an order in the sandbox, as the payment page does.
func (s *site) payAll(orderNo string) {
	s.t.Helper()
	var invoice string
	if err := s.db.Raw(`SELECT p.invoice_no FROM payments p JOIN orders o ON o.checkout_id = p.checkout_id WHERE o.order_no = ?`, orderNo).
		Row().Scan(&invoice); err != nil {
		s.t.Fatal(err)
	}
	res, err := http.PostForm(s.url+"/v1/sandbox/payments/"+invoice, map[string][]string{"action": {"pay"}})
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	var n int
	s.db.Raw("SELECT count(*) FROM orders WHERE order_no = ? AND paid_at IS NOT NULL", orderNo).Scan(&n)
	if n != 1 {
		s.t.Fatalf("%s is not paid (%d)", orderNo, res.StatusCode)
	}
}
