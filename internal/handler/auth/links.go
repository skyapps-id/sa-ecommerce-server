package auth

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Ask for a password link
// @Description Emails a link that sets a new password, valid for an hour. The answer is the same when the address has no account. At most 3 an hour per address.
// @Tags Auth
// @Accept json
// @Produce json
// @Param locale query string false "Language of the email: id (default) or en" Enums(id, en)
// @Param body body model.ForgotPasswordRequest true "Address"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 400 {object} response.ErrorResponse
// @Failure 429 {object} response.ErrorResponse "TOO_MANY_ATTEMPTS, see Retry-After"
// @Router /v1/auth/forgot-password [post]
func (h *AuthHandler) ForgotPassword(c echo.Context) error {
	var req model.ForgotPasswordRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.ForgotPassword(c.Request().Context(), req.Email, client(c)); err != nil {
		return err
	}
	return response.OKMessage(c, "if the address has an account, a link is on its way")
}

// @Summary Set a new password
// @Description Spends the link from the email and signs the account out everywhere.
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.ResetPasswordRequest true "Link token and new password"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 400 {object} response.ErrorResponse
// @Failure 422 {object} response.ErrorResponse "LINK_INVALID"
// @Router /v1/auth/reset-password [post]
func (h *AuthHandler) ResetPassword(c echo.Context) error {
	var req model.ResetPasswordRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.ResetPassword(c.Request().Context(), req.Token, req.Password); err != nil {
		return err
	}
	return response.OKMessage(c, "password changed")
}

// @Summary Verify an email address
// @Description Spends the link from the email; opening it again is fine.
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.VerifyEmailRequest true "Link token"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 400 {object} response.ErrorResponse
// @Failure 422 {object} response.ErrorResponse "LINK_INVALID"
// @Router /v1/auth/verify-email [post]
func (h *AuthHandler) VerifyEmail(c echo.Context) error {
	var req model.VerifyEmailRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.VerifyEmail(c.Request().Context(), req.Token); err != nil {
		return err
	}
	return response.OKMessage(c, "email verified")
}

// @Summary Send the verification email again
// @Description Does nothing when the address is already verified. At most 3 an hour.
// @Tags Account
// @Produce json
// @Security BearerAuth
// @Param locale query string false "Language of the email: id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 401 {object} response.ErrorResponse
// @Failure 429 {object} response.ErrorResponse "TOO_MANY_ATTEMPTS, see Retry-After"
// @Router /v1/account/verify-email [post]
func (h *AuthHandler) SendVerification(c echo.Context) error {
	id := middleware.CustomerFrom(c).Subject.ID
	if err := h.uc.SendVerification(c.Request().Context(), id, client(c)); err != nil {
		return err
	}
	return response.OKMessage(c, "verification email sent")
}
