package router

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	"sa-ecommerce/server/internal/entity"
)

// noSession are the admin routes used before signing in, or to sign out.
var noSession = []string{"POST /v1/admin/auth/login", "POST /v1/admin/auth/logout"}

// unloggedWrites change nothing worth a line in the audit log (RFC 0021 A6).
var unloggedWrites = []string{"POST /v1/admin/uploads/images", "POST /v1/admin/stock-opnames/:id/counts",
	"POST /v1/admin/purchases/calculate", "POST /v1/admin/store-sales/calculate", "POST /v1/admin/bank-reconciliations/:id/tick",
	"PUT /v1/admin/delivery-trips/:id/position", "POST /v1/admin/categories/import/preview",
	"POST /v1/admin/products/import/preview", "POST /v1/admin/suppliers/import/preview",
	"POST /v1/admin/stock-adjustments/import/preview", "POST /v1/admin/stock-opnames/import/preview",
	"POST /v1/admin/stock-opnames/:id/import/preview",
	// Shopee's answer: what it changes is in the order's own history.
	"POST /v1/admin/marketplace/connect", "POST /v1/admin/marketplace/shops/:id/sync", "POST /v1/admin/marketplace/orders/:id/refresh",
	// These are logged by the job they start.
	"POST /v1/admin/data/backups", "POST /v1/admin/data/purge", "POST /v1/admin/data/images/move"}

func TestEveryAdminRouteHasAccess(t *testing.T) {
	table := adminAccess()
	routes := map[string]bool{}
	for _, r := range NewWithEcho(&config.Config{}, &container.Container{}).Routes() {
		if key := r.Method + " " + r.Path; strings.HasPrefix(r.Path, adminPath+"/") && !strings.HasSuffix(r.Path, "*") &&
			slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, r.Method) && !slices.Contains(noSession, key) {
			routes[key] = true
			if _, ok := table[key]; !ok && !isGroupRoot(r.Name) {
				t.Errorf("%s has no line in access.go: nobody can use it", key)
			}
		}
	}
	if len(routes) < 150 {
		t.Fatalf("only %d admin routes found", len(routes))
	}
	for key, a := range table {
		if !routes[key] {
			t.Errorf("%s is in access.go but not a route", key)
		}
		if !a.Anyone && !a.Report && !a.Owner && len(a.Perms) == 0 {
			t.Errorf("%s lets nobody in", key)
		}
		write := !strings.HasPrefix(key, http.MethodGet+" ")
		if write == (a.Action == "") && !slices.Contains(unloggedWrites, key) {
			t.Errorf("%s: action %q", key, a.Action)
		}
		if a.Action != "" && strings.Count(a.Action, ".") != 1 {
			t.Errorf("%s: action %q is not <entity>.<verb>", key, a.Action)
		}
		if a.Anyone && write && key != "PUT /v1/admin/auth/password" {
			t.Errorf("%s: everyone may change it", key)
		}
	}
}

// isGroupRoot is echo's own not-found route of a group with middleware.
func isGroupRoot(name string) bool { return strings.Contains(name, "echo.") }

func TestEveryPermissionIsUsed(t *testing.T) {
	used := map[string]bool{}
	for _, a := range adminAccess() {
		for _, p := range a.Perms {
			used[p] = true
		}
	}
	all := entity.AllPermissions()
	for _, p := range all {
		if !used[p] {
			t.Errorf("%s opens nothing", p)
		}
	}
	for p := range used {
		if !slices.Contains(all, p) {
			t.Errorf("%s is not in the catalog", p)
		}
	}
	for _, p := range entity.Permissions {
		for _, n := range p.Needs {
			if !slices.Contains(all, n) || n == p.Code {
				t.Errorf("%s needs %s", p.Code, n)
			}
		}
	}
}

func TestDemoWrites(t *testing.T) {
	table := adminAccess()
	for _, key := range demoWrites {
		if _, ok := table[key]; !ok {
			t.Errorf("%s is not a route", key)
		}
	}
	for key, a := range table {
		if !a.Demo {
			continue
		}
		for _, bad := range []string{"/users", "/roles", "/auth", "/settings", "/data", "/storage", "/uploads", "/import", "/void", "/cancel"} {
			if strings.Contains(key, bad) || strings.HasPrefix(key, http.MethodDelete) {
				t.Errorf("%s is open to a demo account", key)
			}
		}
	}
}
