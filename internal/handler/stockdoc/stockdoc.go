// Package stockdoc serves the stock documents (RFC 0010 §9): adjustments,
// stock counts and transfers, each draft → posted / cancelled.
package stockdoc

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type StockDocHandler struct {
	uc usecase.StockDocUsecase
}

func NewStockDocHandler(uc usecase.StockDocUsecase) *StockDocHandler {
	return &StockDocHandler{uc: uc}
}

func actor(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }

func filter(c echo.Context) (entity.StockDocFilter, int, int) {
	page, limit := response.ParsePagination(c)
	return entity.StockDocFilter{Statuses: request.CSV[entity.DocStatus](c, "status"),
		WarehouseID: c.QueryParam("warehouse_id"), Search: c.QueryParam("search"), Page: page, Limit: limit}, page, limit
}

// --- Adjustments ------------------------------------------------------------------

// @Summary Stock adjustments
// @Tags Admin Stock Documents
// @Produce json
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(draft,posted,cancelled) collectionFormat(csv)
// @Param warehouse_id query string false "Warehouse"
// @Param search query string false "Number or notes"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.StockDocListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-adjustments [get]
func (h *StockDocHandler) ListAdjustments(c echo.Context) error {
	f, page, limit := filter(c)
	out, err := h.uc.ListAdjustments(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStockDocListResponse(out, page, limit))
}

// @Summary Stock adjustment
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Adjustment ID"
// @Success 200 {object} response.SuccessResponse{data=model.AdjustmentResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/stock-adjustments/{id} [get]
func (h *StockDocHandler) GetAdjustment(c echo.Context) error {
	out, err := h.uc.GetAdjustment(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdjustmentResponse(out))
}

func (h *StockDocHandler) saveAdjustment(c echo.Context, id string, status int) error {
	var req model.AdjustmentRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.SaveAdjustment(c.Request().Context(), actor(c), id, in)
	if err != nil {
		return err
	}
	return c.JSON(status, response.SuccessResponse{Data: model.ToAdjustmentResponse(out)})
}

// @Summary Create a draft adjustment
// @Description Every line names a reason; opening and found add stock (unit_cost per line unit, required while the item has no cost), the others remove it.
// @Tags Admin Stock Documents
// @Accept json
// @Produce json
// @Param body body model.AdjustmentRequest true "Adjustment"
// @Success 201 {object} response.SuccessResponse{data=model.AdjustmentResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-adjustments [post]
func (h *StockDocHandler) CreateAdjustment(c echo.Context) error {
	return h.saveAdjustment(c, "", http.StatusCreated)
}

// @Summary Replace a draft adjustment
// @Tags Admin Stock Documents
// @Accept json
// @Produce json
// @Param id path string true "Adjustment ID"
// @Param body body model.AdjustmentRequest true "Adjustment"
// @Success 200 {object} response.SuccessResponse{data=model.AdjustmentResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-adjustments/{id} [put]
func (h *StockDocHandler) UpdateAdjustment(c echo.Context) error {
	return h.saveAdjustment(c, c.Param("id"), http.StatusOK)
}

// @Summary Post an adjustment
// @Description Numbers it (ADJ-YYYY-NNNNN) and moves the stock; stock never goes below zero.
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Adjustment ID"
// @Success 200 {object} response.SuccessResponse{data=model.AdjustmentResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-adjustments/{id}/post [post]
func (h *StockDocHandler) PostAdjustment(c echo.Context) error {
	out, err := h.uc.PostAdjustment(c.Request().Context(), actor(c), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdjustmentResponse(out))
}

// @Summary Cancel a draft adjustment
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Adjustment ID"
// @Success 200 {object} response.SuccessResponse{data=model.AdjustmentResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-adjustments/{id}/cancel [post]
func (h *StockDocHandler) CancelAdjustment(c echo.Context) error {
	out, err := h.uc.CancelAdjustment(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdjustmentResponse(out))
}

// @Summary Delete a draft adjustment
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Adjustment ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-adjustments/{id} [delete]
func (h *StockDocHandler) DeleteAdjustment(c echo.Context) error {
	if err := h.uc.DeleteAdjustment(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "deleted")
}

// @Summary Adjust a variant's stock now
// @Description The product page's "Atur stok": makes and posts a one-line adjustment.
// @Tags Admin Stock Documents
// @Accept json
// @Produce json
// @Param id path string true "Variant ID"
// @Param body body model.QuickAdjustRequest true "Adjustment"
// @Success 201 {object} response.SuccessResponse{data=model.AdjustmentResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/variants/{id}/stock-adjustments [post]
func (h *StockDocHandler) QuickAdjust(c echo.Context) error {
	var req model.QuickAdjustRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	line, err := req.ToEntity(c.Param("id"))
	if err != nil {
		return err
	}
	out, err := h.uc.QuickAdjust(c.Request().Context(), actor(c), req.WarehouseID, line)
	if err != nil {
		return err
	}
	return response.Created(c, model.ToAdjustmentResponse(out))
}

// --- Stock counts -----------------------------------------------------------------

// @Summary Stock counts
// @Tags Admin Stock Documents
// @Produce json
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(draft,posted,cancelled) collectionFormat(csv)
// @Param warehouse_id query string false "Warehouse"
// @Param search query string false "Number or notes"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.StockDocListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames [get]
func (h *StockDocHandler) ListOpnames(c echo.Context) error {
	f, page, limit := filter(c)
	out, err := h.uc.ListOpnames(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStockDocListResponse(out, page, limit))
}

// @Summary Stock count
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Stock count ID"
// @Success 200 {object} response.SuccessResponse{data=model.OpnameResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/{id} [get]
func (h *StockDocHandler) GetOpname(c echo.Context) error {
	out, err := h.uc.GetOpname(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToOpnameResponse(out))
}

// @Summary Start a stock count
// @Tags Admin Stock Documents
// @Accept json
// @Produce json
// @Param body body model.OpnameRequest true "Stock count"
// @Success 201 {object} response.SuccessResponse{data=model.OpnameResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames [post]
func (h *StockDocHandler) CreateOpname(c echo.Context) error {
	var req model.OpnameRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.CreateOpname(c.Request().Context(), actor(c), in)
	if err != nil {
		return err
	}
	return response.Created(c, model.ToOpnameResponse(out))
}

// @Summary Record counted quantities
// @Description The system quantity is taken when each item is counted; counting a cell again replaces it.
// @Tags Admin Stock Documents
// @Accept json
// @Produce json
// @Param id path string true "Stock count ID"
// @Param body body model.OpnameCountRequest true "Counts"
// @Success 200 {object} response.SuccessResponse{data=model.OpnameResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/{id}/counts [post]
func (h *StockDocHandler) CountOpname(c echo.Context) error {
	var req model.OpnameCountRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	lines, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.CountOpname(c.Request().Context(), actor(c), c.Param("id"), lines, req.Remove)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToOpnameResponse(out))
}

// @Summary Items to count
// @Description Active variants in the count's scope with their stock in its warehouse (at most 200).
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Stock count ID"
// @Param search query string false "Product name or SKU"
// @Param uncounted query bool false "Only items not counted yet"
// @Success 200 {object} response.SuccessResponse{data=[]model.OpnameItemResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/{id}/items [get]
func (h *StockDocHandler) OpnameItems(c echo.Context) error {
	out, err := h.uc.OpnameItems(c.Request().Context(), c.Param("id"), c.QueryParam("search"),
		c.QueryParam("uncounted") == "true")
	if err != nil {
		return err
	}
	return response.OK(c, model.ToOpnameItemsResponse(out))
}

// @Summary Post a stock count
// @Description Adjusts every counted line by its difference (OPN-YYYY-NNNNN); uncounted items stay as they are.
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Stock count ID"
// @Success 200 {object} response.SuccessResponse{data=model.OpnameResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/{id}/post [post]
func (h *StockDocHandler) PostOpname(c echo.Context) error {
	out, err := h.uc.PostOpname(c.Request().Context(), actor(c), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToOpnameResponse(out))
}

// @Summary Cancel a stock count
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Stock count ID"
// @Success 200 {object} response.SuccessResponse{data=model.OpnameResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/{id}/cancel [post]
func (h *StockDocHandler) CancelOpname(c echo.Context) error {
	out, err := h.uc.CancelOpname(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToOpnameResponse(out))
}

// @Summary Delete a draft stock count
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Stock count ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/{id} [delete]
func (h *StockDocHandler) DeleteOpname(c echo.Context) error {
	if err := h.uc.DeleteOpname(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "deleted")
}

// --- Transfers --------------------------------------------------------------------

// @Summary Stock transfers
// @Tags Admin Stock Documents
// @Produce json
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(draft,posted,cancelled) collectionFormat(csv)
// @Param warehouse_id query string false "Source or destination warehouse"
// @Param search query string false "Number or notes"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.StockDocListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-transfers [get]
func (h *StockDocHandler) ListTransfers(c echo.Context) error {
	f, page, limit := filter(c)
	out, err := h.uc.ListTransfers(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStockDocListResponse(out, page, limit))
}

// @Summary Stock transfer
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Transfer ID"
// @Success 200 {object} response.SuccessResponse{data=model.TransferResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/stock-transfers/{id} [get]
func (h *StockDocHandler) GetTransfer(c echo.Context) error {
	out, err := h.uc.GetTransfer(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToTransferResponse(out))
}

func (h *StockDocHandler) saveTransfer(c echo.Context, id string, status int) error {
	var req model.TransferRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.SaveTransfer(c.Request().Context(), actor(c), id, in)
	if err != nil {
		return err
	}
	return c.JSON(status, response.SuccessResponse{Data: model.ToTransferResponse(out)})
}

// @Summary Create a draft transfer
// @Tags Admin Stock Documents
// @Accept json
// @Produce json
// @Param body body model.TransferRequest true "Transfer"
// @Success 201 {object} response.SuccessResponse{data=model.TransferResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-transfers [post]
func (h *StockDocHandler) CreateTransfer(c echo.Context) error {
	return h.saveTransfer(c, "", http.StatusCreated)
}

// @Summary Replace a draft transfer
// @Tags Admin Stock Documents
// @Accept json
// @Produce json
// @Param id path string true "Transfer ID"
// @Param body body model.TransferRequest true "Transfer"
// @Success 200 {object} response.SuccessResponse{data=model.TransferResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-transfers/{id} [put]
func (h *StockDocHandler) UpdateTransfer(c echo.Context) error {
	return h.saveTransfer(c, c.Param("id"), http.StatusOK)
}

// @Summary Post a transfer
// @Description Moves the stock with its batch and cost (TRF-YYYY-NNNNN).
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Transfer ID"
// @Success 200 {object} response.SuccessResponse{data=model.TransferResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-transfers/{id}/post [post]
func (h *StockDocHandler) PostTransfer(c echo.Context) error {
	out, err := h.uc.PostTransfer(c.Request().Context(), actor(c), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToTransferResponse(out))
}

// @Summary Cancel a draft transfer
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Transfer ID"
// @Success 200 {object} response.SuccessResponse{data=model.TransferResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-transfers/{id}/cancel [post]
func (h *StockDocHandler) CancelTransfer(c echo.Context) error {
	out, err := h.uc.CancelTransfer(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToTransferResponse(out))
}

// @Summary Delete a draft transfer
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Transfer ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/stock-transfers/{id} [delete]
func (h *StockDocHandler) DeleteTransfer(c echo.Context) error {
	if err := h.uc.DeleteTransfer(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "deleted")
}
