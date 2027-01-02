package middleware

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
)

// Access is who may use one admin route, and how the audit log calls a change
// it makes (RFC 0021).
type Access struct {
	// Perms: any of them is enough. Empty with Anyone unset refuses everybody.
	Perms []string
	// Anyone lets every signed-in admin in.
	Anyone bool
	// Owner is for the Owner alone; no role can be given it (RFC 0025).
	Owner bool
	// Report takes the permission from the report's :code.
	Report bool
	// Company is what every branch shares: only for admins who reach them all
	// (RFC 0027 §6).
	Company bool
	// Demo lets a demo account make this change too; without it, it only reads.
	Demo bool
	// Action is "<entity>.<verb>"; empty is not logged.
	Action string
}

// AccessKey finds a route's Access: "POST /v1/admin/orders/:order_no/ship".
func AccessKey(method, path string) string { return method + " " + path }

func (a Access) allows(c echo.Context, admin *entity.Admin) bool {
	if a.Company && !admin.AllBranches {
		return false
	}
	if a.Anyone {
		return true
	}
	if a.Owner {
		return admin.Role != nil && admin.Role.IsOwner()
	}
	if a.Report {
		return admin.Can(entity.ReportPermission(c.Param("code")))
	}
	return admin.Can(a.Perms...)
}

// Authorize lets a signed-in admin use only what their role allows. A route
// missing from table is refused: a new one stays shut until it is listed.
func Authorize(table map[string]Access) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			a, ok := table[AccessKey(c.Request().Method, c.Path())]
			if !ok || !a.allows(c, AdminFrom(c).Subject) {
				return apperror.New(apperror.Forbidden, "your role does not allow this")
			}
			if r := AdminFrom(c).Subject.Role; r != nil && r.IsDemo() && c.Request().Method != http.MethodGet && !a.Demo {
				return apperror.New(apperror.DemoAccount, "a demo account cannot change this")
			}
			return next(c)
		}
	}
}

// Admin is all an admin route needs: a session, a role that allows it, and the
// audit log.
func Admin(table map[string]Access, auth usecase.AuthUsecase, audit usecase.AuditUsecase, secureCookie bool) echo.MiddlewareFunc {
	require, authorize, log := RequireAdmin(auth, secureCookie), Authorize(table), Audit(table, audit)
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		checked := require(authorize(log(next)))
		return func(c echo.Context) error {
			if c.Get(snapshotKey) != nil {
				return next(c)
			}
			return checked(c)
		}
	}
}
