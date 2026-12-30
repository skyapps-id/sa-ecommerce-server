// Package provider serves the dashboard's payment gateway and carrier
// connections (RFC 0022 §5).
package provider

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type ProviderHandler struct {
	uc usecase.ProviderUsecase
}

func NewProviderHandler(uc usecase.ProviderUsecase) *ProviderHandler { return &ProviderHandler{uc: uc} }

func (h *ProviderHandler) list(c echo.Context) error {
	return response.OK(c, model.ToProviderListResponse(h.uc.CanStoreKeys(), h.uc.States()))
}

// @Summary Payment and shipping providers
// @Description What each needs, whether it is connected and what goes to it. Secrets are never returned, only a hint of them.
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ProviderListResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/providers [get]
func (h *ProviderHandler) List(c echo.Context) error { return h.list(c) }

// @Summary Connect a provider or change its keys
// @Description Applies at once. A secret left out is kept, unless a field that rebinds changes. Errors are keyed like secrets.api_key.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param provider path string true "Provider"
// @Param body body model.ProviderRequest true "Fields"
// @Success 200 {object} response.SuccessResponse{data=model.ProviderListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "SETTINGS_SECRET_MISSING"
// @Router /v1/admin/settings/providers/{provider} [put]
func (h *ProviderHandler) Save(c echo.Context) error {
	var req model.ProviderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.Save(c.Request().Context(), c.Param("provider"), req.Entity()); err != nil {
		return err
	}
	return h.list(c)
}

// @Summary Disconnect a provider
// @Description Forgets its keys. Refused while a payment kind or service group goes to it.
// @Tags Admin Settings
// @Produce json
// @Param provider path string true "Provider"
// @Success 200 {object} response.SuccessResponse{data=model.ProviderListResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "PROVIDER_IN_USE"
// @Router /v1/admin/settings/providers/{provider} [delete]
func (h *ProviderHandler) Disconnect(c echo.Context) error {
	if err := h.uc.Disconnect(c.Request().Context(), c.Param("provider")); err != nil {
		return err
	}
	return h.list(c)
}

// @Summary Test a provider's keys
// @Description Asks the provider with the fields sent, on top of the saved ones. Saves nothing.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param provider path string true "Provider"
// @Param body body model.ProviderRequest true "Fields"
// @Success 200 {object} response.SuccessResponse{data=model.ProviderTestResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/settings/providers/{provider}/test [post]
func (h *ProviderHandler) Test(c echo.Context) error {
	var req model.ProviderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	t, err := h.uc.Test(c.Request().Context(), c.Param("provider"), req.Entity())
	if err != nil {
		return err
	}
	return response.OK(c, model.ProviderTestResponse{OK: t.OK, Reason: t.Reason})
}

// @Summary Who takes each kind of payment
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.PaymentRoutesResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/payment-routes [get]
func (h *ProviderHandler) PaymentRoutes(c echo.Context) error {
	return response.OK(c, model.ToPaymentRoutesResponse(h.uc.PaymentRoutes()))
}

// @Summary Choose who takes each kind of payment, and the methods on offer
// @Description Applies at once. Payments already started stay with their provider.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.PaymentRoutesRequest true "Routes"
// @Success 200 {object} response.SuccessResponse{data=model.PaymentRoutesResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/settings/payment-routes [put]
func (h *ProviderHandler) SavePaymentRoutes(c echo.Context) error {
	var req model.PaymentRoutesRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.SavePaymentRoutes(c.Request().Context(), req.Entity()); err != nil {
		return err
	}
	return h.PaymentRoutes(c)
}

// @Summary Who carries each group of services
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ShippingRoutes}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/shipping-routes [get]
func (h *ProviderHandler) ShippingRoutes(c echo.Context) error {
	return response.OK(c, model.ShippingRoutes(h.uc.ShippingRoutes()))
}

// @Summary Choose who carries each group of services
// @Description Applies at once. Orders already placed stay with the provider that quoted them.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.ShippingRoutes true "Routes"
// @Success 200 {object} response.SuccessResponse{data=model.ShippingRoutes}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/settings/shipping-routes [put]
func (h *ProviderHandler) SaveShippingRoutes(c echo.Context) error {
	var req model.ShippingRoutes
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.SaveShippingRoutes(c.Request().Context(), entity.ShippingRoutes(req)); err != nil {
		return err
	}
	return h.ShippingRoutes(c)
}
