package router

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// provider finds a row of the providers' list.
func provider(t *testing.T, data any, id string) obj {
	t.Helper()
	for _, r := range data.(obj)["list"].([]any) {
		if r.(obj)["id"] == id && r.(obj)["sandbox"] == false {
			return r.(obj)
		}
	}
	t.Fatalf("no %s in %v", id, data)
	return nil
}

func TestProvidersFromTheDashboard(t *testing.T) {
	s := openSite(t)
	owner := s.signIn(ownerEmail)
	owner.add("toko@toko.id", s.role("warehouse"))
	staff := s.signIn("toko@toko.id")
	for _, r := range [][2]string{{"GET", "/settings/providers"}, {"PUT", "/settings/providers/biteship"}, {"DELETE", "/settings/providers/biteship"},
		{"POST", "/settings/providers/biteship/test"}, {"PUT", "/settings/payment-routes"}, {"PUT", "/settings/shipping-routes"},
		{"GET", "/settings/couriers"}, {"PUT", "/settings/couriers"}} {
		staff.refused("FORBIDDEN", r[0], r[1], nil)
	}

	owner.refused("VALIDATION_FAILED", "PUT", "/settings/shipping-routes", obj{"routes": obj{"regular": "biteship"}})
	keys := obj{"values": obj{"collection": "drop_off"}, "secrets": obj{"api_key": "RAHASIA-api-key-0001", "webhook_secret": "RAHASIA-webhook-0002"}}
	got := provider(t, owner.ok("PUT", "/settings/providers/biteship", keys), "biteship")
	if got["configured"] != true || got["source"] != "dashboard" || got["values"].(obj)["collection"] != "drop_off" ||
		got["values"].(obj)["webhook_header"] == "" || strings.Contains(fmt.Sprint(got), "RAHASIA") {
		t.Fatalf("biteship = %v", got)
	}
	doku := obj{"values": obj{"client_id": "MCH-1"}, "secrets": obj{"secret_key": "RAHASIA-doku-key-0003"}}
	owner.ok("PUT", "/settings/providers/doku", doku)

	// Split: each kind and group with its own provider.
	owner.ok("PUT", "/settings/shipping-routes", obj{"routes": obj{"same_day": "sandbox", "regular": "biteship"}})
	pay := owner.ok("PUT", "/settings/payment-routes", obj{"routes": obj{"qris": "sandbox", "va": "doku"},
		"methods": []string{"sandbox:SANDBOX_QRIS", "doku:VIRTUAL_ACCOUNT_BCA"}}).(obj)
	if pay["routes"].(obj)["va"] != "doku" || len(pay["methods"].([]any)) != 2 || len(pay["available"].([]any)) < 10 {
		t.Fatalf("payment routes = %v", pay)
	}
	owner.refused("PROVIDER_IN_USE", "DELETE", "/settings/providers/biteship", nil)
	from := map[string]bool{}
	for _, c := range owner.ok("PUT", "/settings/couriers", obj{"enabled_couriers": []string{"biteship:jne"}}).(obj)["couriers"].([]any) {
		from[fmt.Sprint(c.(obj)["provider"])] = true
	}
	if !from["sandbox"] || !from["biteship"] || len(from) != 2 {
		t.Fatalf("couriers from %v", from)
	}

	owner.ok("PUT", "/settings/shipping-routes", obj{"routes": obj{"regular": "sandbox"}})
	if got := provider(t, owner.ok("DELETE", "/settings/providers/biteship", nil), "biteship"); got["configured"] != false || len(got["secrets"].(obj)) != 0 {
		t.Fatalf("still connected: %v", got)
	}

	// Every change is in the log, no key is anywhere.
	var actions []string
	for _, r := range owner.ok("GET", "/audit-logs?limit=50", nil).(obj)["list"].([]any) {
		actions = append(actions, fmt.Sprint(r.(obj)["action"]))
	}
	for _, a := range []string{"settings.update_provider", "settings.disconnect_provider", "settings.update_payment_routes", "settings.update_shipping_routes"} {
		if !slices.Contains(actions, a) {
			t.Errorf("%s is not logged: %v", a, actions)
		}
	}
	var n int
	if err := s.db.Raw("SELECT (SELECT count(*) FROM audit_logs WHERE audit_logs::text LIKE '%RAHASIA%') + (SELECT count(*) FROM store_settings WHERE value::text LIKE '%RAHASIA%')").
		Row().Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d rows hold a key: %v", n, err)
	}
}
