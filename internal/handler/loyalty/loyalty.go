// Package loyalty serves loyalty settings and the shopper's own points (RFC 0015).
package loyalty

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type LoyaltyHandler struct {
	uc usecase.LoyaltyUsecase
}

func NewLoyaltyHandler(uc usecase.LoyaltyUsecase) *LoyaltyHandler { return &LoyaltyHandler{uc: uc} }

// @Summary Loyalty settings
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.LoyaltySettingsBody}
// @Router /v1/admin/settings/loyalty [get]
func (h *LoyaltyHandler) GetSettings(c echo.Context) error {
	s, err := h.uc.Settings(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToLoyaltySettingsBody(s))
}

// @Summary Save loyalty settings
// @Description The rate applies to orders completed from now on; tier limits apply at once. One tier must start at 0 points. Errors are keyed like tiers[0].name.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.LoyaltySettingsBody true "Settings"
// @Success 200 {object} response.SuccessResponse{data=model.LoyaltySettingsBody}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Router /v1/admin/settings/loyalty [put]
func (h *LoyaltyHandler) PutSettings(c echo.Context) error {
	var req model.LoyaltySettingsBody
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.Entity()
	if err != nil {
		return err
	}
	s, err := h.uc.SaveSettings(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToLoyaltySettingsBody(s))
}

// @Summary My points and tier
// @Tags Account
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.SuccessResponse{data=model.LoyaltyStatusResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/account/loyalty [get]
func (h *LoyaltyHandler) Mine(c echo.Context) error {
	s, err := h.uc.Status(c.Request().Context(), middleware.CustomerFrom(c).Subject.ID)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToLoyaltyStatusResponse(s))
}
