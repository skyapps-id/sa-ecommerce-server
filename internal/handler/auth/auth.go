package auth

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/ports/usecase"
)

type AuthHandler struct {
	uc           usecase.AuthUsecase
	audit        usecase.AuditUsecase
	secureCookie bool
}

func NewAuthHandler(uc usecase.AuthUsecase, audit usecase.AuditUsecase, secureCookie bool) *AuthHandler {
	return &AuthHandler{uc: uc, audit: audit, secureCookie: secureCookie}
}

// client is who is signing in. RealIP honours X-Forwarded-For only from
// trusted proxies (router sets the IP extractor).
func client(c echo.Context) entity.Client {
	return entity.Client{IP: c.RealIP(), UserAgent: c.Request().UserAgent(), Locale: locale.Parse(c.QueryParam("locale"))}
}
