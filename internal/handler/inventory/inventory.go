// Package inventory serves the admin's stock module.
package inventory

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type InventoryHandler struct {
	uc usecase.InventoryUsecase
}

func NewInventoryHandler(uc usecase.InventoryUsecase) *InventoryHandler {
	return &InventoryHandler{uc: uc}
}

// @Summary Stock per variant
// @Description Every variant with its stock. counts are per level for the same search, whatever level is chosen.
// @Tags Admin Inventory
// @Produce json
// @Param search query string false "Product name or SKU"
// @Param level query string false "low (1 up to low_at available) or out (none available)"
// @Param sort query string false "name (default) or available (least first)"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.StockListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock [get]
func (h *InventoryHandler) Stock(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.Stock(c.Request().Context(), entity.StockFilter{
		Search: c.QueryParam("search"),
		Level:  entity.StockLevel(c.QueryParam("level")),
		Sort:   entity.StockSort(c.QueryParam("sort")),
		Page:   page,
		Limit:  limit,
	})
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return response.OK(c, model.ToStockListResponse(out, page, limit))
}

// @Summary Stock ledger
// @Description Every stock change of every variant, newest first, each with its variant's stock right after it.
// @Tags Admin Inventory
// @Produce json
// @Param search query string false "Product name, SKU, order number or note"
// @Param reason query string false "initial, adjustment, order_reserve, order_commit, order_release or order_restock"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.StockLedgerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-movements [get]
func (h *InventoryHandler) Movements(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.Movements(c.Request().Context(), entity.StockMovementFilter{
		Search: c.QueryParam("search"),
		Reason: c.QueryParam("reason"),
		Page:   page,
		Limit:  limit,
	})
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return response.OK(c, model.ToStockLedgerResponse(out, page, limit))
}
