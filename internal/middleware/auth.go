package middleware

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
)

// AdminCookie carries the admin session (RFC 0006 S3). Its path keeps it off
// every request outside /v1/admin.
const (
	AdminCookie     = "sa_admin_session"
	adminCookiePath = "/v1/admin"

	adminKey    = "auth.admin"
	customerKey = "auth.customer"
)

// SetAdminCookie stores the session token where scripts cannot read it.
func SetAdminCookie(c echo.Context, token string, expires time.Time, secure bool) {
	c.SetCookie(&http.Cookie{
		Name:     AdminCookie,
		Value:    token,
		Path:     adminCookiePath,
		Expires:  expires,
		MaxAge:   max(int(expires.Sub(clock.Now()).Seconds()), 1),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	})
}

func ClearAdminCookie(c echo.Context, secure bool) {
	c.SetCookie(&http.Cookie{
		Name:     AdminCookie,
		Value:    "",
		Path:     adminCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	})
}

// AdminToken reads the admin session cookie, "" when absent.
func AdminToken(c echo.Context) string {
	ck, err := c.Cookie(AdminCookie)
	if err != nil {
		return ""
	}
	return ck.Value
}

// BearerToken reads "Authorization: Bearer <token>", "" when absent.
func BearerToken(c echo.Context) string {
	h := c.Request().Header.Get(echo.HeaderAuthorization)
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// RequireAdmin rejects requests without a live admin session and re-issues the
// cookie when the session's expiry moved forward.
func RequireAdmin(uc usecase.AuthUsecase, secureCookie bool) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			auth, err := uc.AdminAuthenticate(c.Request().Context(), AdminToken(c))
			if err != nil {
				return err
			}
			if auth.Renewed {
				SetAdminCookie(c, AdminToken(c), auth.Session.ExpiresAt, secureCookie)
			}
			c.Set(adminKey, auth)
			c.SetRequest(c.Request().WithContext(branch.With(c.Request().Context(), branchScope(c, auth.Subject))))
			return next(c)
		}
	}
}

// BranchHeader narrows the lists to the branch chosen at the top of the
// dashboard; downloads and event streams, which send no headers, use ?branch=.
const BranchHeader = "X-Branch-ID"

func branchScope(c echo.Context, a *entity.Admin) branch.Scope {
	s := branch.Scope{All: a.AllBranches, IDs: a.BranchIDs, Selected: c.Request().Header.Get(BranchHeader)}
	if s.Selected == "" {
		s.Selected = c.QueryParam("branch")
	}
	return s
}

// RequireCustomer rejects requests without a live customer session. The front
// server sends the token as a bearer token (RFC 0006 S4).
func RequireCustomer(uc usecase.AuthUsecase) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			auth, err := uc.CustomerAuthenticate(c.Request().Context(), BearerToken(c))
			if err != nil {
				return err
			}
			c.Set(customerKey, auth)
			return next(c)
		}
	}
}

// OptionalCustomer lets a request through signed out when it has no bearer
// token, but rejects one whose token is no longer valid, so the front server
// learns that its session ended.
func OptionalCustomer(uc usecase.AuthUsecase) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if BearerToken(c) == "" {
				return next(c)
			}
			return RequireCustomer(uc)(next)(c)
		}
	}
}

// AdminFrom is the admin RequireAdmin let through.
func AdminFrom(c echo.Context) *entity.Authenticated[entity.Admin] {
	a, _ := c.Get(adminKey).(*entity.Authenticated[entity.Admin])
	return a
}

// CustomerFrom is the customer RequireCustomer let through.
func CustomerFrom(c echo.Context) *entity.Authenticated[entity.Customer] {
	a, _ := c.Get(customerKey).(*entity.Authenticated[entity.Customer])
	return a
}

// CheckOrigin refuses data-changing requests sent by a page outside allowed,
// a CSRF guard on top of the SameSite cookie (RFC 0006). Requests without an
// Origin header (curl, server to server) carry no browser cookie risk.
func CheckOrigin(allowed []string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			switch c.Request().Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				return next(c)
			}
			origin := c.Request().Header.Get(echo.HeaderOrigin)
			if origin != "" && !slices.Contains(allowed, origin) {
				return apperror.New(apperror.Forbidden, "origin not allowed")
			}
			return next(c)
		}
	}
}
