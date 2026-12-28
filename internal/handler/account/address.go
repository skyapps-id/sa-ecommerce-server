package account

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary List saved addresses
// @Description The default address comes first.
// @Tags Account
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.SuccessResponse{data=model.AddressListResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/account/addresses [get]
func (h *AccountHandler) ListAddresses(c echo.Context) error {
	out, err := h.uc.ListAddresses(c.Request().Context(), customerID(c))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAddressListResponse(out))
}

// @Summary Add an address
// @Description The first address becomes the default. At most 20 addresses. Region names and, when empty, the postal code come from region_code.
// @Tags Account
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body model.AddressRequest true "Address"
// @Success 201 {object} response.SuccessResponse{data=model.AddressResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "ADDRESS_LIMIT_REACHED"
// @Router /v1/account/addresses [post]
func (h *AccountHandler) CreateAddress(c echo.Context) error {
	var req model.AddressRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.CreateAddress(c.Request().Context(), customerID(c), req.Entity(""))
	if err != nil {
		return err
	}
	return response.Created(c, model.ToAddressResponse(out))
}

// @Summary Update an address
// @Tags Account
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Address ID"
// @Param body body model.AddressRequest true "Address"
// @Success 200 {object} response.SuccessResponse{data=model.AddressResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse "ADDRESS_NOT_FOUND"
// @Router /v1/account/addresses/{id} [put]
func (h *AccountHandler) UpdateAddress(c echo.Context) error {
	var req model.AddressRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.UpdateAddress(c.Request().Context(), customerID(c), req.Entity(c.Param("id")))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAddressResponse(out))
}

// @Summary Delete an address
// @Description Deleting the default makes the newest remaining address the default.
// @Tags Account
// @Produce json
// @Security BearerAuth
// @Param id path string true "Address ID"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse "ADDRESS_NOT_FOUND"
// @Router /v1/account/addresses/{id} [delete]
func (h *AccountHandler) DeleteAddress(c echo.Context) error {
	if err := h.uc.DeleteAddress(c.Request().Context(), customerID(c), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "address deleted")
}
