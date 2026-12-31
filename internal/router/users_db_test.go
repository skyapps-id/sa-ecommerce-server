package router

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/utils"
)

// The dashboard's API as its users meet it, on a throwaway database: see
// TEST_DATABASE_URL in the finance tests.

type site struct {
	t   *testing.T
	db  *gorm.DB
	url string
}

const (
	ownerEmail = "owner@toko.id"
	pass       = "rahasia123"
)

func openSite(t *testing.T) *site {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	root, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "users_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
	if _, err := root.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := driver.NewPostgresDB(u.String(), "silent")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() {
		_ = sqlDB.Close()
		if _, err := root.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Log(err)
		}
		_ = root.Close()
	})
	m := migration.NewMigrator(sqlDB)
	migration.RegisterAll(m)
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{PublicURL: "http://localhost:8080", FrontURL: "http://localhost:5173"}
	cfg.Payment.Provider, cfg.Shipping.Provider, cfg.Mail.Provider = "sandbox", "sandbox", "sandbox"
	cfg.Payment.SandboxSecret, cfg.Shipping.SandboxSecret = "test", "test"
	cfg.Order.TokenSecret = strings.Repeat("x", 32)
	cfg.SettingsSecret = strings.Repeat("s", 32)
	cfg.Session.AdminTTL, cfg.Session.CustomerTTL = time.Hour, time.Hour
	c, err := container.New(cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.AuthUsecase.CreateAdmin(context.Background(), ownerEmail, "Olla Owner", pass); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewWithEcho(cfg, c))
	t.Cleanup(srv.Close)
	return &site{t: t, db: db, url: srv.URL}
}

type user struct {
	*site
	cookie *http.Cookie
}

type obj = map[string]any

// call returns the status, the data and the error code.
func (u *user) call(method, path string, body any) (int, any, string) {
	u.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, u.url+"/v1/admin"+path, bytes.NewReader(b))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if u.cookie != nil {
		req.AddCookie(u.cookie)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		u.t.Fatal(err)
	}
	defer res.Body.Close()
	for _, c := range res.Cookies() {
		u.cookie = c
	}
	raw, _ := io.ReadAll(res.Body)
	var out struct {
		Data  any
		Error struct{ Code string }
	}
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out.Data, out.Error.Code
}

func (u *user) ok(method, path string, body any) any {
	u.t.Helper()
	status, data, code := u.call(method, path, body)
	if status >= 300 {
		u.t.Fatalf("%s %s = %d %s", method, path, status, code)
	}
	return data
}

func (u *user) refused(want, method, path string, body any) {
	u.t.Helper()
	if status, _, code := u.call(method, path, body); code != want {
		u.t.Errorf("%s %s = %d %q, want %s", method, path, status, code, want)
	}
}

func (s *site) signIn(email string) *user {
	s.t.Helper()
	u := &user{site: s}
	u.ok("POST", "/auth/login", obj{"email": email, "password": pass})
	return u
}

func (s *site) hq() string {
	s.t.Helper()
	var id string
	if err := s.db.Raw("SELECT id FROM branches WHERE is_hq").Row().Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s *site) role(code string) string {
	s.t.Helper()
	var id string
	if err := s.db.Raw("SELECT id FROM roles WHERE code = ?", code).Row().Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (u *user) add(email, role string) string {
	u.t.Helper()
	return u.ok("POST", "/users", obj{"name": "Staf " + email, "email": email, "role_id": role, "is_active": true, "password": pass, "all_branches": true}).(obj)["id"].(string)
}

func TestRolesDecideWhatUsersReach(t *testing.T) {
	s := openSite(t)
	owner := s.signIn(ownerEmail)
	owner.add("gudang@toko.id", s.role("warehouse"))
	staff := s.signIn("gudang@toko.id")

	me := staff.ok("GET", "/auth/me", nil).(obj)
	if fmt.Sprint(me["role"].(obj)["code"]) != "warehouse" || len(me["permissions"].([]any)) == 0 {
		t.Fatalf("me = %v", me)
	}
	staff.ok("GET", "/stock", nil)
	staff.ok("GET", "/orders", nil)
	staff.ok("GET", "/categories", nil)
	staff.ok("GET", "/reports/tables/stock-low", nil)
	for _, r := range [][2]string{{"GET", "/users"}, {"GET", "/audit-logs"}, {"GET", "/cash-accounts"}, {"GET", "/ledger/accounts"},
		{"GET", "/reports/sales"}, {"GET", "/reports/tables/sales-summary?from=2026-12-01&to=2026-12-02"}, {"GET", "/settings/seo"},
		{"PUT", "/settings/store"}, {"POST", "/products"}, {"POST", "/orders/X/cancel"}, {"POST", "/roles"}} {
		staff.refused("FORBIDDEN", r[0], r[1], nil)
	}
	(&user{site: s}).refused("UNAUTHORIZED", "GET", "/stock", nil)

	// A change to the role counts from the next request on.
	owner.ok("PUT", "/roles/"+s.role("warehouse"), obj{"name": "Staf Gudang", "permissions": []string{"purchase.pay"}})
	staff.refused("FORBIDDEN", "GET", "/stock-movements", nil)
	staff.ok("GET", "/purchases", nil) // paying needs seeing them

	// They pick an account to pay from, without its balance.
	if got := staff.ok("GET", "/cash-accounts", nil).([]any)[0].(obj)["balance"]; got != "" {
		t.Errorf("balance shown: %v", got)
	}
	if got := owner.ok("GET", "/cash-accounts", nil).([]any)[0].(obj)["balance"]; got != "0" {
		t.Errorf("owner's balance = %v", got)
	}
}

func TestManagingUsers(t *testing.T) {
	s := openSite(t)
	owner := s.signIn(ownerEmail)
	me := owner.ok("GET", "/auth/me", nil).(obj)["id"].(string)
	body := func(email, role string, active bool) obj {
		return obj{"name": "Nama", "email": email, "role_id": role, "is_active": active}
	}
	boss := owner.ok("POST", "/roles", obj{"name": "Kepala Staf", "permissions": []string{"user.manage", "role.manage", "order.process"}}).(obj)
	if fmt.Sprint(boss["permissions"]) != "[order.view order.process user.manage role.manage]" {
		t.Errorf("permissions = %v", boss["permissions"])
	}
	chiefID := owner.add("kepala@toko.id", boss["id"].(string))
	chief := s.signIn("kepala@toko.id")
	staffID := owner.add("staf@toko.id", s.role("orders"))
	staff := s.signIn("staf@toko.id")

	owner.refused("EMAIL_TAKEN", "POST", "/users", obj{"name": "X", "email": "STAF@toko.id", "role_id": s.role("orders"), "password": pass})
	owner.refused("OWN_ACCOUNT", "PUT", "/users/"+me, body(ownerEmail, s.role("manager"), true))
	owner.refused("OWN_ACCOUNT", "PUT", "/users/"+me, body(ownerEmail, s.role("owner"), false))
	owner.refused("OWN_ACCOUNT", "PUT", "/users/"+me+"/password", obj{"password": pass})
	owner.ok("PUT", "/users/"+me, body(ownerEmail, s.role("owner"), true))
	owner.refused("USER_NOT_FOUND", "GET", "/users/"+utils.NewID(), nil)

	// Nobody hands out, or takes from others, what they do not have.
	chief.refused("PRIVILEGE_TOO_HIGH", "PUT", "/users/"+me, body(ownerEmail, s.role("orders"), true))
	chief.refused("PRIVILEGE_TOO_HIGH", "PUT", "/users/"+me+"/password", obj{"password": pass})
	chief.refused("PRIVILEGE_TOO_HIGH", "PUT", "/users/"+staffID, body("staf@toko.id", boss["id"].(string), true))
	chief.refused("PRIVILEGE_TOO_HIGH", "POST", "/users", obj{"name": "X", "email": "x@toko.id", "role_id": s.role("owner"), "password": pass})
	chief.refused("PRIVILEGE_TOO_HIGH", "POST", "/roles", obj{"name": "Kas", "permissions": []string{"cash.view"}})
	chief.refused("PRIVILEGE_TOO_HIGH", "PUT", "/roles/"+boss["id"].(string), obj{"name": "Kepala Staf", "permissions": []string{"user.manage", "cash.view"}})
	chief.refused("OWN_ACCOUNT", "PUT", "/users/"+chiefID, body("kepala@toko.id", s.role("orders"), true))

	// Roles.
	owner.refused("ROLE_LOCKED", "PUT", "/roles/"+s.role("owner"), obj{"name": "Owner", "permissions": []string{"order.view"}})
	owner.refused("ROLE_LOCKED", "PUT", "/roles/"+s.role("manager"), obj{"name": "Bos", "permissions": []string{"order.view"}})
	owner.refused("ROLE_LOCKED", "DELETE", "/roles/"+s.role("manager"), nil)
	owner.refused("ROLE_IN_USE", "DELETE", "/roles/"+boss["id"].(string), nil)
	owner.refused("ROLE_NAME_TAKEN", "POST", "/roles", obj{"name": "kepala staf", "permissions": []string{"order.view"}})
	owner.refused("VALIDATION_FAILED", "POST", "/roles", obj{"name": "Baru", "permissions": []string{"nope"}})
	owner.ok("DELETE", "/roles/"+owner.ok("POST", "/roles", obj{"name": "Sementara", "permissions": []string{"order.view"}}).(obj)["id"].(string), nil)

	// Switching off and a new password end the sessions.
	owner.ok("PUT", "/users/"+staffID+"/password", obj{"password": pass})
	staff.refused("UNAUTHORIZED", "GET", "/orders", nil)
	staff = s.signIn("staf@toko.id")
	owner.ok("PUT", "/users/"+staffID, body("staf@toko.id", s.role("orders"), false))
	staff.refused("UNAUTHORIZED", "GET", "/orders", nil)
	(&user{site: s}).refused("INVALID_CREDENTIALS", "POST", "/auth/login", obj{"email": "staf@toko.id", "password": pass})

	// Their own password: this device stays, the others go.
	other := s.signIn("kepala@toko.id")
	chief.refused("VALIDATION_FAILED", "PUT", "/auth/password", obj{"current_password": "salah-sekali", "new_password": "rahasia456"})
	chief.ok("PUT", "/auth/password", obj{"current_password": pass, "new_password": "rahasia456"})
	chief.ok("GET", "/users", nil)
	other.refused("UNAUTHORIZED", "GET", "/users", nil)

	list := owner.ok("GET", "/users?active=false", nil).(obj)["list"].([]any)
	if len(list) != 1 || list[0].(obj)["email"] != "staf@toko.id" {
		t.Errorf("switched off = %v", list)
	}
	if list = owner.ok("GET", "/users?q=kepala&role="+boss["id"].(string), nil).(obj)["list"].([]any); len(list) != 1 {
		t.Errorf("found = %v", list)
	}
}

func TestAuditLog(t *testing.T) {
	s := openSite(t)
	owner := s.signIn(ownerEmail)
	(&user{site: s}).refused("INVALID_CREDENTIALS", "POST", "/auth/login", obj{"email": ownerEmail, "password": "password-salah"})
	(&user{site: s}).refused("INVALID_CREDENTIALS", "POST", "/auth/login", obj{"email": pass, "password": "x"}) // typed in the wrong box

	cat := owner.ok("POST", "/categories", obj{"name": "Dapur", "slug": "dapur", "is_active": true}).(obj)["id"].(string)
	owner.ok("PUT", "/categories/"+cat, obj{"name": "Dapur Bersih", "slug": "dapur", "is_active": true})
	owner.refused("VALIDATION_FAILED", "PUT", "/categories/"+cat, obj{"name": ""})
	owner.ok("DELETE", "/categories/"+cat, nil)
	unit := owner.ok("POST", "/units", obj{"code": "KRG", "name": "Karung"}).(obj)["id"].(string)
	owner.ok("PUT", "/units/"+unit, obj{"code": "KRG", "name": "Karung Besar"}) // no GET of its own: read from the list
	owner.ok("PUT", "/settings/reviews", obj{"enabled": false})
	staff := owner.add("staf@toko.id", s.role("orders"))
	owner.ok("PUT", "/users/"+staff+"/password", obj{"password": "rahasia-baru"})

	rows := owner.ok("GET", "/audit-logs?limit=50", nil).(obj)["list"].([]any)
	var got []string
	for i := len(rows) - 1; i >= 0; i-- { // oldest first
		r := rows[i].(obj)
		var changes []string
		for _, c := range r["changes"].([]any) {
			c := c.(obj)
			if r["action"] == "category.create" || r["action"] == "unit.create" || r["action"] == "user.create" || r["action"] == "category.delete" {
				continue // everything it was made with
			}
			changes = append(changes, fmt.Sprintf("%v:%v>%v", c["field"], c["old"], c["new"]))
		}
		got = append(got, strings.TrimSpace(fmt.Sprintf("%v [%v] %v", r["action"], r["label"], strings.Join(changes, " "))))
		if r["user_id"] == "" != (r["action"] == "auth.login_failed") {
			t.Errorf("%v by %q", r["action"], r["user"])
		}
	}
	want := []string{"auth.login [owner@toko.id]", "auth.login_failed [owner@toko.id]", "category.create [Dapur]",
		"category.update [Dapur Bersih] name:Dapur>Dapur Bersih", "category.delete [Dapur Bersih]", "unit.create [Karung]",
		"unit.update [Karung Besar] name:Karung>Karung Besar", "settings.update_reviews [] enabled:true>false",
		"user.create [Staf staf@toko.id]", "user.set_password [Staf staf@toko.id] password:<nil>>***"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var leaked int
	if err := s.db.Raw("SELECT count(*) FROM audit_logs WHERE audit_logs::text LIKE '%rahasia%' OR audit_logs::text LIKE '%password-salah%'").
		Row().Scan(&leaked); err != nil || leaked != 0 {
		t.Errorf("%d rows hold a password (%v)", leaked, err)
	}

	count := func(q string) int { return len(owner.ok("GET", "/audit-logs?"+q, nil).(obj)["list"].([]any)) }
	for q, want := range map[string]int{"entity=category": 3, "entity=category,unit": 5, "q=dapur%20b": 2, "from=2020-01-01&to=2020-01-31": 0,
		"user=" + owner.ok("GET", "/auth/me", nil).(obj)["id"].(string): 9} {
		if n := count(q); n != want {
			t.Errorf("%s: %d rows, want %d", q, n, want)
		}
	}
	for _, q := range []string{"UPDATE audit_logs SET actor = 'x'", "DELETE FROM audit_logs", "TRUNCATE audit_logs"} {
		if s.db.Exec(q).Error == nil {
			t.Errorf("%s went through", q)
		}
	}
}
