package order

import (
	"encoding/json"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary List refunds
// @Description Orders waiting for a refund, then refunds made, each newest first.
// @Tags Admin Orders
// @Produce json
// @Param status query []string false "Any of these; empty for all" Enums(waiting_account,ready,done) collectionFormat(csv)
// @Param q query string false "Order number, shopper, phone, account number or holder"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.RefundListResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Router /v1/admin/refunds [get]
func (a *AdminOrderHandler) Refunds(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	rows, more, err := a.h.uc.Refunds(c.Request().Context(), entity.RefundFilter{
		Statuses: request.CSV[entity.RefundStatus](c, "status"), Query: c.QueryParam("q"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToRefundListResponse(rows, page, limit, more))
}

// @Summary Set where a refund goes (admin)
// @Description For a shopper who tells the store by phone or chat.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.BankAccountRequest true "The bank account"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION: no refund pending"
// @Router /v1/admin/orders/{order_no}/refund-account [put]
func (a *AdminOrderHandler) SetRefundAccount(c echo.Context) error {
	var req model.BankAccountRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.AdminSetRefundAccount(c.Request().Context(), c.Param("order_no"), adminID(c), req.ToInput())
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Refuse a refund account
// @Description The transfer failed or the holder does not match: the shopper reads why and gives another account.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.RejectRefundAccountRequest true "Why, shown to the shopper"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: reason"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION"
// @Router /v1/admin/orders/{order_no}/refund-account/reject [post]
func (a *AdminOrderHandler) RejectRefundAccount(c echo.Context) error {
	var req model.RejectRefundAccountRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.RejectRefundAccount(c.Request().Context(), c.Param("order_no"), adminID(c), req.Reason)
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Follow every order
// @Description A server-sent event stream: an "order" event (model.OrderEventResponse) each time an order is placed or changes, and "resync" when some may have been missed. The stream ends by itself after half an hour, and the browser reconnects.
// @Tags Admin Orders
// @Produce text/event-stream
// @Success 200 {object} model.OrderEventResponse
// @Router /v1/admin/orders/events [get]
func (a *AdminOrderHandler) Events(c echo.Context) error {
	ids, stop := a.h.uc.WatchAll()
	defer stop()
	const resync = "event: resync\ndata: {}\n\n"
	return stream(c, ids, func(id string) string {
		if id == "" {
			return resync
		}
		o, err := a.h.uc.Peek(c.Request().Context(), id)
		if err != nil {
			return resync
		}
		if !branch.Shows(c.Request().Context(), o.BranchID) {
			return ""
		}
		b, err := json.Marshal(model.OrderEventResponse{OrderNo: o.OrderNo, Status: string(o.Status), ContactName: o.ContactName,
			Total: money.String(o.Total), NeedsRefund: o.NeedsRefund, CreatedAt: o.CreatedAt, PaidAt: o.PaidAt})
		if err != nil {
			return resync
		}
		return "event: order\ndata: " + string(b) + "\n\n"
	})
}
