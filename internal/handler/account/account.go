package account

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

// AccountHandler serves the signed-in customer; routes sit behind
// middleware.RequireCustomer.
type AccountHandler struct {
	uc usecase.AccountUsecase
}

func NewAccountHandler(uc usecase.AccountUsecase) *AccountHandler {
	return &AccountHandler{uc: uc}
}

func customerID(c echo.Context) string { return middleware.CustomerFrom(c).Subject.ID }

// @Summary Signed-in customer
// @Tags Account
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.SuccessResponse{data=model.CustomerResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/account [get]
func (h *AccountHandler) Get(c echo.Context) error {
	return response.OK(c, model.ToCustomerResponse(middleware.CustomerFrom(c).Subject))
}

// @Summary Update profile
// @Tags Account
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body model.ProfileRequest true "Profile"
// @Success 200 {object} response.SuccessResponse{data=model.CustomerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/account [put]
func (h *AccountHandler) Update(c echo.Context) error {
	var req model.ProfileRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.UpdateProfile(c.Request().Context(), customerID(c), req.Name, req.Phone)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCustomerResponse(out))
}

// @Summary Change password
// @Description Signs out every other device of this account.
// @Tags Account
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body model.ChangePasswordRequest true "Passwords"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED; details.current_password = incorrect"
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/account/password [put]
func (h *AccountHandler) ChangePassword(c echo.Context) error {
	var req model.ChangePasswordRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	auth := middleware.CustomerFrom(c)
	if err := h.uc.ChangePassword(c.Request().Context(), auth.Subject.ID, auth.Session.ID,
		req.CurrentPassword, req.NewPassword); err != nil {
		return err
	}
	return response.OKMessage(c, "password changed")
}
