// Package inventory serves the admin's stock module (RFC 0010 §12): stock,
// the stock card, batches, warehouses and units.
package inventory

import (
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type InventoryHandler struct {
	uc usecase.InventoryUsecase
}

func NewInventoryHandler(uc usecase.InventoryUsecase) *InventoryHandler {
	return &InventoryHandler{uc: uc}
}

func date(c echo.Context, field string) (*time.Time, error) {
	v := c.QueryParam(field)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return nil, apperror.New(apperror.ValidationFailed, "invalid "+field).
			WithDetails(map[string]string{field: "format YYYY-MM-DD"})
	}
	return &t, nil
}

// csv reads a comma-separated query parameter, skipping empty parts.
func csv[T ~string](c echo.Context, field string) []T {
	var out []T
	for part := range strings.SplitSeq(c.QueryParam(field), ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, T(part))
		}
	}
	return out
}

// @Summary Stock per variant
// @Description Every variant with its stock summed over all warehouses, or the chosen ones. total_value is all stock in those warehouses, whatever else is filtered.
// @Tags Admin Inventory
// @Produce json
// @Param search query string false "Product name or SKU; 8, 12, 13 or 14 digits match a barcode exactly"
// @Param warehouse_id query []string false "Warehouses, comma separated; empty sums all" collectionFormat(csv)
// @Param category_id query string false "Category"
// @Param level query []string false "Any of, comma separated: in (something on hand), low (above 0 up to the product's minimum), out (none available)" collectionFormat(csv) Enums(in,low,out)
// @Param expiring query bool false "Only items with a batch expiring within expiry_warning_days (or expired)"
// @Param sort query string false "name (default), available (least first) or value (most first)"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.StockListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock [get]
func (h *InventoryHandler) Stock(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.Stock(c.Request().Context(), entity.StockFilter{
		Search:       c.QueryParam("search"),
		WarehouseIDs: csv[string](c, "warehouse_id"),
		CategoryID:   c.QueryParam("category_id"),
		Levels:       csv[entity.StockLevel](c, "level"),
		Expiring:     c.QueryParam("expiring") == "true",
		Sort:         entity.StockSort(c.QueryParam("sort")),
		Page:         page,
		Limit:        limit,
	})
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return response.OK(c, model.ToStockListResponse(out, page, limit))
}

// @Summary Stock card
// @Description Stock movements, newest first, each with the cell's stock right after it and its cost.
// @Tags Admin Inventory
// @Produce json
// @Param variant_id query string false "One variant"
// @Param warehouse_id query string false "One warehouse"
// @Param type query string false "receipt, issue, adjustment, return_in, return_out, transfer_in, transfer_out or reversal"
// @Param search query string false "Product name, SKU, document number or notes"
// @Param from query string false "Business date from (YYYY-MM-DD)"
// @Param to query string false "Business date to (YYYY-MM-DD)"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.LedgerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-movements [get]
func (h *InventoryHandler) Ledger(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	from, err := date(c, "from")
	if err != nil {
		return err
	}
	to, err := date(c, "to")
	if err != nil {
		return err
	}
	out, err := h.uc.Ledger(c.Request().Context(), entity.LedgerFilter{
		VariantID:   c.QueryParam("variant_id"),
		WarehouseID: c.QueryParam("warehouse_id"),
		Type:        entity.MovementType(c.QueryParam("type")),
		Search:      c.QueryParam("search"),
		From:        from,
		To:          to,
		Page:        page,
		Limit:       limit,
	})
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return response.OK(c, model.ToLedgerResponse(out, page, limit))
}

// @Summary Batches of a variant
// @Description Batches still holding stock, earliest expiry first, per warehouse.
// @Tags Admin Inventory
// @Produce json
// @Param id path string true "Variant ID"
// @Success 200 {object} response.SuccessResponse{data=[]model.BatchRowResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/variants/{id}/batches [get]
func (h *InventoryHandler) Batches(c echo.Context) error {
	out, err := h.uc.Batches(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBatchRowsResponse(out, clock.Today()))
}

// @Summary Warehouses
// @Description Every warehouse, the online one first.
// @Tags Admin Inventory
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.WarehouseResponse}
// @Router /v1/admin/warehouses [get]
func (h *InventoryHandler) Warehouses(c echo.Context) error {
	out, err := h.uc.Warehouses(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToWarehousesResponse(out))
}

// @Summary Create warehouse
// @Tags Admin Inventory
// @Accept json
// @Produce json
// @Param body body model.WarehouseRequest true "Warehouse"
// @Success 201 {object} response.SuccessResponse{data=model.WarehouseResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/warehouses [post]
func (h *InventoryHandler) CreateWarehouse(c echo.Context) error {
	var req model.WarehouseRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveWarehouse(c.Request().Context(), "", entity.Warehouse{Code: req.Code, Name: req.Name, Address: req.Address})
	if err != nil {
		return err
	}
	return response.Created(c, model.ToWarehouseResponse(out))
}

// @Summary Update warehouse
// @Tags Admin Inventory
// @Accept json
// @Produce json
// @Param id path string true "Warehouse ID"
// @Param body body model.WarehouseRequest true "Warehouse"
// @Success 200 {object} response.SuccessResponse{data=model.WarehouseResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/warehouses/{id} [put]
func (h *InventoryHandler) UpdateWarehouse(c echo.Context) error {
	var req model.WarehouseRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveWarehouse(c.Request().Context(), c.Param("id"), entity.Warehouse{Code: req.Code, Name: req.Name, Address: req.Address})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToWarehouseResponse(out))
}

// @Summary Switch a warehouse on or off
// @Description Off only when it holds no stock and online orders do not ship from it.
// @Tags Admin Inventory
// @Accept json
// @Produce json
// @Param id path string true "Warehouse ID"
// @Param body body model.ActiveRequest true "State"
// @Success 200 {object} response.SuccessResponse{data=model.WarehouseResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/warehouses/{id}/active [put]
func (h *InventoryHandler) SetWarehouseActive(c echo.Context) error {
	var req model.ActiveRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SetWarehouseActive(c.Request().Context(), c.Param("id"), req.IsActive)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToWarehouseResponse(out))
}

// @Summary Ship online orders from a warehouse
// @Description Refused while unpaid orders still hold stock in the current online warehouse.
// @Tags Admin Inventory
// @Produce json
// @Param id path string true "Warehouse ID"
// @Success 200 {object} response.SuccessResponse{data=model.WarehouseResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/warehouses/{id}/online [post]
func (h *InventoryHandler) SetOnlineWarehouse(c echo.Context) error {
	out, err := h.uc.SetOnlineWarehouse(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToWarehouseResponse(out))
}

// @Summary Units of measure
// @Tags Admin Inventory
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.UnitResponse}
// @Router /v1/admin/units [get]
func (h *InventoryHandler) Units(c echo.Context) error {
	out, err := h.uc.Units(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToUnitsResponse(out))
}

func unitOf(req model.UnitRequest) entity.Unit {
	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}
	return entity.Unit{Code: req.Code, Name: req.Name, AllowDecimal: req.AllowDecimal, IsActive: active}
}

// @Summary Create unit
// @Tags Admin Inventory
// @Accept json
// @Produce json
// @Param body body model.UnitRequest true "Unit"
// @Success 201 {object} response.SuccessResponse{data=model.UnitResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/units [post]
func (h *InventoryHandler) CreateUnit(c echo.Context) error {
	var req model.UnitRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveUnit(c.Request().Context(), "", unitOf(req))
	if err != nil {
		return err
	}
	return response.Created(c, model.ToUnitResponse(out))
}

// @Summary Update unit
// @Description A unit in use keeps allowing decimals and stays on; a built-in unit keeps its code.
// @Tags Admin Inventory
// @Accept json
// @Produce json
// @Param id path string true "Unit ID"
// @Param body body model.UnitRequest true "Unit"
// @Success 200 {object} response.SuccessResponse{data=model.UnitResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/units/{id} [put]
func (h *InventoryHandler) UpdateUnit(c echo.Context) error {
	var req model.UnitRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveUnit(c.Request().Context(), c.Param("id"), unitOf(req))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToUnitResponse(out))
}
