package auth

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Customer sign up
// @Description Creates the account and signs it in. The front server keeps the
// @Description token in its own httpOnly cookie.
// @Tags Auth
// @Accept json
// @Produce json
// @Param locale query string false "Language of the verification email: id (default) or en" Enums(id, en)
// @Param body body model.RegisterRequest true "Account"
// @Success 201 {object} response.SuccessResponse{data=model.CustomerSessionResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED; details.email is 'disposable' for a throwaway email service"
// @Failure 409 {object} response.ErrorResponse "EMAIL_TAKEN"
// @Failure 429 {object} response.ErrorResponse "TOO_MANY_ATTEMPTS, see Retry-After"
// @Router /v1/auth/register [post]
func (h *AuthHandler) Register(c echo.Context) error {
	var req model.RegisterRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in := entity.Customer{Name: req.Name, Email: req.Email, Phone: req.Phone}
	cust, tok, err := h.uc.CustomerRegister(c.Request().Context(), in, req.Password, client(c))
	if err != nil {
		return err
	}
	return response.Created(c, model.ToCustomerSessionResponse(cust, tok))
}

// @Summary Customer sign in
// @Tags Auth
// @Accept json
// @Produce json
// @Param body body model.LoginRequest true "Credentials"
// @Success 200 {object} response.SuccessResponse{data=model.CustomerSessionResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse "INVALID_CREDENTIALS"
// @Failure 429 {object} response.ErrorResponse "TOO_MANY_ATTEMPTS, see Retry-After"
// @Router /v1/auth/login [post]
func (h *AuthHandler) Login(c echo.Context) error {
	var req model.LoginRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	cust, tok, err := h.uc.CustomerLogin(c.Request().Context(), req.Email, req.Password, client(c))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCustomerSessionResponse(cust, tok))
}

// @Summary Customer sign out
// @Description Ends the bearer token's session; an unknown token is not an error.
// @Tags Auth
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Router /v1/auth/logout [post]
func (h *AuthHandler) Logout(c echo.Context) error {
	if err := h.uc.Logout(c.Request().Context(), middleware.BearerToken(c)); err != nil {
		return err
	}
	return response.OKMessage(c, "signed out")
}
