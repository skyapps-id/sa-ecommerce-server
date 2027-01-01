// Package storesale serves RFC 0029: sales made in a store.
package storesale

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type StoreSaleHandler struct {
	uc usecase.StoreSaleUsecase
}

func NewStoreSaleHandler(uc usecase.StoreSaleUsecase) *StoreSaleHandler {
	return &StoreSaleHandler{uc: uc}
}

func actor(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }

func reply(c echo.Context, s *entity.StoreSale, err error) error {
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStoreSaleResponse(s))
}

// @Summary Store sales
// @Tags Admin Store Sales
// @Produce json
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(draft,posted,cancelled,voided) collectionFormat(csv)
// @Param payment_method query []string false "Any of these, comma separated; empty for all" Enums(cash,transfer,qris,credit) collectionFormat(csv)
// @Param owing query bool false "Only sales not fully paid"
// @Param customer_id query string false "One customer"
// @Param from query string false "First business date, yyyy-mm-dd"
// @Param to query string false "Last business date, yyyy-mm-dd"
// @Param search query string false "Number, number of a return, buyer or notes"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.StoreSaleListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/store-sales [get]
func (h *StoreSaleHandler) List(c echo.Context) error {
	var dec model.DecimalFields
	from, to := c.QueryParam("from"), c.QueryParam("to")
	page, limit := response.ParsePagination(c)
	f := entity.StoreSaleFilter{Statuses: request.CSV[entity.StoreSaleStatus](c, "status"),
		Methods: request.CSV[entity.StorePayment](c, "payment_method"), From: dec.Date("from", &from), To: dec.Date("to", &to),
		Owing: c.QueryParam("owing") == "true", CustomerID: c.QueryParam("customer_id"), Search: c.QueryParam("search"), Page: page, Limit: limit}
	if err := dec.Err(); err != nil {
		return err
	}
	out, err := h.uc.List(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStoreSaleListResponse(out, page, limit))
}

// @Summary Items to sell in a store
// @Description At most 20 variants with their units and what the warehouse has available. Without costs.
// @Tags Admin Store Sales
// @Produce json
// @Param warehouse_id query string true "Warehouse sold from"
// @Param search query string false "Product name or SKU; 8, 12, 13 or 14 digits match a barcode exactly"
// @Success 200 {object} response.SuccessResponse{data=[]model.StoreItemResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/store-sales/items [get]
func (h *StoreSaleHandler) Items(c echo.Context) error {
	out, err := h.uc.Items(c.Request().Context(), c.QueryParam("warehouse_id"), c.QueryParam("search"))
	if err != nil {
		return err
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return response.OK(c, model.ToStoreItemsResponse(out))
}

// @Summary Store sale
// @Tags Admin Store Sales
// @Produce json
// @Param id path string true "Sale ID"
// @Success 200 {object} response.SuccessResponse{data=model.StoreSaleResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/store-sales/{id} [get]
func (h *StoreSaleHandler) Get(c echo.Context) error {
	out, err := h.uc.Get(c.Request().Context(), c.Param("id"))
	return reply(c, out, err)
}

func bind(c echo.Context) (entity.StoreSaleInput, error) {
	var req model.StoreSaleRequest
	if err := request.Bind(c, &req); err != nil {
		return entity.StoreSaleInput{}, err
	}
	return req.ToEntity()
}

// @Summary Price a store sale
// @Description Computes every amount exactly as posting would, without saving.
// @Tags Admin Store Sales
// @Accept json
// @Produce json
// @Param body body model.StoreSaleRequest true "Sale"
// @Success 200 {object} response.SuccessResponse{data=model.StoreSaleResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/store-sales/calculate [post]
func (h *StoreSaleHandler) Calculate(c echo.Context) error {
	in, err := bind(c)
	if err != nil {
		return err
	}
	out, err := h.uc.Calculate(c.Request().Context(), in)
	return reply(c, out, err)
}

// @Summary Create a draft store sale
// @Tags Admin Store Sales
// @Accept json
// @Produce json
// @Param body body model.StoreSaleRequest true "Sale"
// @Success 201 {object} response.SuccessResponse{data=model.StoreSaleResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/store-sales [post]
func (h *StoreSaleHandler) Create(c echo.Context) error {
	in, err := bind(c)
	if err != nil {
		return err
	}
	out, err := h.uc.Save(c.Request().Context(), actor(c), "", in)
	if err != nil {
		return err
	}
	return response.Created(c, model.ToStoreSaleResponse(out))
}

// @Summary Replace a draft store sale
// @Tags Admin Store Sales
// @Accept json
// @Produce json
// @Param id path string true "Sale ID"
// @Param body body model.StoreSaleRequest true "Sale"
// @Success 200 {object} response.SuccessResponse{data=model.StoreSaleResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/store-sales/{id} [put]
func (h *StoreSaleHandler) Update(c echo.Context) error {
	in, err := bind(c)
	if err != nil {
		return err
	}
	out, err := h.uc.Save(c.Request().Context(), actor(c), c.Param("id"), in)
	return reply(c, out, err)
}

// @Summary Post a store sale
// @Description Numbers it (SO-YYYY-NNNNN), takes the goods out of the stock and the money in. INSUFFICIENT_STOCK when the goods are gone or held by online orders, CREDIT_LIMIT_EXCEEDED when the buyer would owe too much.
// @Tags Admin Store Sales
// @Produce json
// @Param id path string true "Sale ID"
// @Success 200 {object} response.SuccessResponse{data=model.StoreSaleResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/store-sales/{id}/post [post]
func (h *StoreSaleHandler) Post(c echo.Context) error {
	out, err := h.uc.Post(c.Request().Context(), actor(c), c.Param("id"))
	return reply(c, out, err)
}

// @Summary Cancel a draft store sale
// @Tags Admin Store Sales
// @Produce json
// @Param id path string true "Sale ID"
// @Success 200 {object} response.SuccessResponse{data=model.StoreSaleResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/store-sales/{id}/cancel [post]
func (h *StoreSaleHandler) Cancel(c echo.Context) error {
	out, err := h.uc.Cancel(c.Request().Context(), c.Param("id"))
	return reply(c, out, err)
}

// @Summary Delete a draft store sale
// @Tags Admin Store Sales
// @Produce json
// @Param id path string true "Sale ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/store-sales/{id} [delete]
func (h *StoreSaleHandler) Delete(c echo.Context) error {
	if err := h.uc.Delete(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "deleted")
}

// @Summary Void a posted store sale
// @Description Puts the goods back at their cost and takes the money out again. Refused once goods were returned (STORE_SALE_HAS_RETURNS), later payments stand (STORE_SALE_HAS_PAYMENTS) or the money is ticked in a bank reconciliation (ENTRY_RECONCILED).
// @Tags Admin Store Sales
// @Accept json
// @Produce json
// @Param id path string true "Sale ID"
// @Param body body model.VoidRequest true "Reason"
// @Success 200 {object} response.SuccessResponse{data=model.StoreSaleResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/store-sales/{id}/void [post]
func (h *StoreSaleHandler) Void(c echo.Context) error {
	var req model.VoidRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.Void(c.Request().Context(), actor(c), c.Param("id"), req.Reason)
	return reply(c, out, err)
}

// @Summary Take goods of a store sale back
// @Description Posted at once (RSO-YYYY-NNNNN): the goods' share of the price goes off what the buyer owes and the rest is paid out, and what can be sold again goes back to the stock at the cost it left with. RETURN_QTY_EXCEEDED above what is left of a line. Gives the sale.
// @Tags Admin Store Sales
// @Accept json
// @Produce json
// @Param id path string true "Sale ID"
// @Param body body model.StoreSaleReturnRequest true "Return"
// @Success 200 {object} response.SuccessResponse{data=model.StoreSaleResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/store-sales/{id}/returns [post]
func (h *StoreSaleHandler) Return(c echo.Context) error {
	var req model.StoreSaleReturnRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.Return(c.Request().Context(), actor(c), c.Param("id"), in)
	return reply(c, out, err)
}
