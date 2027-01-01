// Package transfer sets which bank accounts shoppers may send money to (RFC 0030).
package transfer

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type TransferHandler struct{ uc usecase.TransferUsecase }

func NewTransferHandler(uc usecase.TransferUsecase) *TransferHandler { return &TransferHandler{uc: uc} }

// @Summary Bank transfer settings
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.TransferSettingsResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/bank-transfer [get]
func (h *TransferHandler) Get(c echo.Context) error {
	s, banks, err := h.uc.Settings(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToTransferSettingsResponse(s, banks))
}

// @Summary Save bank transfer settings
// @Description Whether shoppers may pay by bank transfer, and to which accounts.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.TransferSettingsRequest true "Settings"
// @Success 200 {object} response.SuccessResponse{data=model.TransferSettingsResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: account_ids"
// @Router /v1/admin/settings/bank-transfer [put]
func (h *TransferHandler) Put(c echo.Context) error {
	var req model.TransferSettingsRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.Save(c.Request().Context(), entity.TransferSettings{Enabled: req.Enabled, AccountIDs: req.AccountIDs}); err != nil {
		return err
	}
	return h.Get(c)
}
