package router

import (
	"context"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/password"
	"sa-ecommerce/server/internal/repository/admin"
)

// A demo account looks around like an Owner, and leaves no damage.
func TestDemoAccount(t *testing.T) {
	s := openSite(t)
	hash, err := password.Hash(pass)
	if err != nil {
		t.Fatal(err)
	}
	a := &entity.Admin{Email: "demo@toko.id", Name: "Demo", PasswordHash: hash, IsActive: true, AllBranches: true, Role: &entity.Role{Code: entity.RoleDemo}}
	if err := admin.NewRepository(s.db).Create(context.Background(), s.db, a); err != nil {
		t.Fatal(err)
	}

	// Strangers guessing wrong do not lock the account.
	guest := &user{site: s}
	for range 6 {
		guest.refused("INVALID_CREDENTIALS", "POST", "/auth/login", obj{"email": a.Email, "password": "salah12345"})
	}
	demo, owner := s.signIn(a.Email), s.signIn(ownerEmail)

	if got := demo.ok("GET", "/auth/me", nil).(obj)["permissions"].([]any); len(got) != len(entity.Permissions) {
		t.Errorf("demo has %d permissions", len(got))
	}
	for _, p := range []string{"/orders", "/users", "/roles", "/audit-logs", "/ledger/accounts", "/settings/store", "/settings/providers", "/reports/tables/payments"} {
		demo.ok("GET", p, nil)
	}
	demo.refused("FORBIDDEN", "GET", "/data/backups", nil)
	demo.refused("FORBIDDEN", "POST", "/data/purge", obj{})

	me := a.ID
	for _, c := range [][2]string{{"PUT", "/auth/password"}, {"POST", "/users"}, {"PUT", "/users/" + me}, {"PUT", "/users/" + me + "/password"},
		{"POST", "/roles"}, {"PUT", "/settings/store"}, {"PUT", "/settings/bank-transfer"}, {"POST", "/products"}, {"POST", "/uploads/images"},
		{"POST", "/drivers"}, {"POST", "/store-sales/" + me + "/void"}, {"DELETE", "/purchases/" + me}, {"POST", "/ledger/close"}} {
		demo.refused("DEMO_ACCOUNT", c[0], c[1], obj{})
	}
	demo.ok("POST", "/customers", obj{"name": "Budi", "phone": "081234567890"})

	owner.refused("ROLE_LOCKED", "PUT", "/roles/"+s.role("demo"), obj{"name": "Demo", "permissions": []string{"order.view"}})
	boss := owner.ok("POST", "/roles", obj{"name": "Kepala", "permissions": []string{"user.manage"}}).(obj)
	owner.add("kepala@toko.id", boss["id"].(string))
	s.signIn("kepala@toko.id").refused("PRIVILEGE_TOO_HIGH", "POST", "/users",
		obj{"name": "X", "email": "x@toko.id", "role_id": s.role("demo"), "password": pass, "is_active": true, "all_branches": true})
}
