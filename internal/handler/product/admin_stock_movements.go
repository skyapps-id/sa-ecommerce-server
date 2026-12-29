package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary List variant stock movements
// @Description The variant's stock ledger, newest first. Each row carries the stock right after it.
// @Tags Admin Products
// @Produce json
// @Param id path string true "Variant ID"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.StockMovementListResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/variants/{id}/stock-movements [get]
func (h *ProductHandler) StockMovements(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.StockMovements(c.Request().Context(), c.Param("id"), page, limit)
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return response.OK(c, model.ToStockMovementListResponse(out, page, limit))
}
