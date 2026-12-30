package auth

import (
	"errors"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Admin sign in
// @Description Sets the httpOnly cookie sa_admin_session (path /v1/admin); call
// @Description admin endpoints with credentials included.
// @Tags Admin Auth
// @Accept json
// @Produce json
// @Param body body model.LoginRequest true "Credentials"
// @Success 200 {object} response.SuccessResponse{data=model.AdminResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse "INVALID_CREDENTIALS"
// @Failure 429 {object} response.ErrorResponse "TOO_MANY_ATTEMPTS, see Retry-After"
// @Router /v1/admin/auth/login [post]
func (h *AuthHandler) AdminLogin(c echo.Context) error {
	var req model.LoginRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	ctx := c.Request().Context()
	a, tok, err := h.uc.AdminLogin(ctx, req.Email, req.Password, client(c))
	log := entity.AuditLog{Action: "auth.login", Entity: "auth", IP: c.RealIP(), UserAgent: c.Request().UserAgent()}
	if err != nil {
		var appErr *apperror.AppError
		// Not what was typed when it is no address: it may be the password.
		if email, ok := contact.NormalizeEmail(req.Email); ok && errors.As(err, &appErr) && appErr.BizCode == apperror.InvalidCredentials {
			log.Action, log.Label = "auth.login_failed", email
			h.audit.Record(ctx, log)
		}
		return err
	}
	log.AdminID, log.Actor, log.Label = a.ID, a.Name, a.Email
	h.audit.Record(ctx, log)
	middleware.SetAdminCookie(c, tok.Token, tok.ExpiresAt, h.secureCookie)
	return response.OK(c, model.ToAdminResponse(a))
}

// @Summary Admin sign out
// @Description Ends the session in the cookie, if any, and clears the cookie.
// @Tags Admin Auth
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Router /v1/admin/auth/logout [post]
func (h *AuthHandler) AdminLogout(c echo.Context) error {
	if err := h.uc.Logout(c.Request().Context(), middleware.AdminToken(c)); err != nil {
		return err
	}
	middleware.ClearAdminCookie(c, h.secureCookie)
	return response.OKMessage(c, "signed out")
}

// @Summary Signed-in admin
// @Tags Admin Auth
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.AdminResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/auth/me [get]
func (h *AuthHandler) AdminMe(c echo.Context) error {
	return response.OK(c, model.ToAdminResponse(middleware.AdminFrom(c).Subject))
}

// @Summary Change your own password
// @Description Signs out every other device.
// @Tags Admin Auth
// @Accept json
// @Produce json
// @Param body body model.AdminPasswordRequest true "Passwords"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED (details: current_password, new_password)"
// @Failure 429 {object} response.ErrorResponse "TOO_MANY_ATTEMPTS"
// @Router /v1/admin/auth/password [put]
func (h *AuthHandler) AdminChangePassword(c echo.Context) error {
	var req model.AdminPasswordRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	me := middleware.AdminFrom(c)
	if err := h.uc.ChangeAdminPassword(c.Request().Context(), me.Subject.ID, me.Session.ID, req.CurrentPassword, req.NewPassword); err != nil {
		return err
	}
	return response.OKMessage(c, "saved")
}
