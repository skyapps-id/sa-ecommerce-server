package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Adjust variant stock
// @Description Adds delta to stock on hand and records it in the stock ledger.
// @Tags Admin Products
// @Accept json
// @Produce json
// @Param id path string true "Variant ID"
// @Param body body model.StockAdjustmentRequest true "Adjustment"
// @Success 200 {object} response.SuccessResponse{data=model.ProductVariantResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/variants/{id}/stock-adjustments [post]
func (h *ProductHandler) AdjustStock(c echo.Context) error {
	var req model.StockAdjustmentRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	v, err := h.uc.AdjustStock(c.Request().Context(), c.Param("id"), req.Delta, req.Note)
	if err != nil {
		return err
	}
	// The label needs the product's option names; the admin reloads the product.
	return response.OK(c, model.ToProductVariantResponse(v, nil))
}
