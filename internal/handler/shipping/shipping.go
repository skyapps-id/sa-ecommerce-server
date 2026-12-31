// Package shipping serves the admin's delivery settings.
package shipping

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type ShippingHandler struct {
	uc usecase.ShippingUsecase
}

func NewShippingHandler(uc usecase.ShippingUsecase) *ShippingHandler {
	return &ShippingHandler{uc: uc}
}

// @Summary How a branch ships
// @Description Origin, provider couriers offered, the store's own courier and pick-up; also the couriers of every provider in use.
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ShippingSettingsResponse}
// @Failure 401 {object} response.ErrorResponse
// @Param id path string true "Branch ID"
// @Router /v1/admin/branches/{id}/shipping [get]
func (h *ShippingHandler) Get(c echo.Context) error {
	s, err := h.uc.Settings(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToShippingSettingsResponse(s, h.uc.ProviderCouriers()))
}

// @Summary Save how a branch ships
// @Description enabled_couriers is saved for every branch. Region names are filled from the codes. Errors are keyed like store_courier.zones[0].price.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.ShippingSettingsRequest true "Settings"
// @Success 200 {object} response.SuccessResponse{data=model.ShippingSettingsResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Param id path string true "Branch ID"
// @Router /v1/admin/branches/{id}/shipping [put]
func (h *ShippingHandler) Put(c echo.Context) error {
	var req model.ShippingSettingsRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.Entity()
	if err != nil {
		return err
	}
	s, err := h.uc.SaveSettings(c.Request().Context(), c.Param("id"), in)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToShippingSettingsResponse(s, h.uc.ProviderCouriers()))
}
