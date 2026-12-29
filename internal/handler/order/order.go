// Package order shows a shopper's orders. A guest proves access with the
// order's token in X-Order-Token (sent by the front server, never in a URL);
// a signed-in customer with the bearer token.
package order

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

const tokenHeader = "X-Order-Token"

type OrderHandler struct {
	uc       usecase.OrderUsecase
	shipping usecase.ShippingUsecase
}

func NewOrderHandler(uc usecase.OrderUsecase, shipping usecase.ShippingUsecase) *OrderHandler {
	return &OrderHandler{uc: uc, shipping: shipping}
}

func access(c echo.Context) usecase.OrderAccess {
	a := usecase.OrderAccess{Token: c.Request().Header.Get(tokenHeader)}
	if cu := middleware.CustomerFrom(c); cu != nil {
		a.CustomerID = cu.Subject.ID
	}
	return a
}

func reply(c echo.Context, v any) error {
	c.Response().Header().Set(echo.HeaderCacheControl, "private, no-store")
	return response.OK(c, v)
}

// @Summary Get an order
// @Tags Orders
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Success 200 {object} response.SuccessResponse{data=model.OrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND, also when the token does not match"
// @Router /v1/orders/{order_no} [get]
func (h *OrderHandler) Get(c echo.Context) error {
	ctx := c.Request().Context()
	o, err := h.uc.Get(ctx, c.Param("order_no"), access(c))
	if err != nil {
		return err
	}
	out := model.ToOrderResponse(o)
	if out.IsPickup {
		s, err := h.shipping.Settings(ctx)
		if err != nil {
			return err
		}
		out = out.WithPickup(s)
	}
	return reply(c, out)
}

// @Summary Cancel an unpaid order
// @Description Only while waiting for payment; the stock goes back.
// @Tags Orders
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Success 200 {object} response.SuccessResponse{data=model.OrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION"
// @Router /v1/orders/{order_no}/cancel [post]
func (h *OrderHandler) Cancel(c echo.Context) error {
	o, err := h.uc.Cancel(c.Request().Context(), c.Param("order_no"), access(c))
	if err != nil {
		return err
	}
	return reply(c, model.ToOrderResponse(o))
}

// @Summary Pay an order
// @Description Starts a payment with the chosen method, or returns the open one. A virtual account or QRIS gets a code, shown by GET /v1/orders/{order_no}; other methods return their payment page. Choosing another method closes the open attempt.
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Param locale query string false "Language of the page after paying" Enums(id, en)
// @Param body body model.PayOrderRequest false "The payment method"
// @Success 200 {object} response.SuccessResponse{data=model.PayOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED (details: payment_method)"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION or ORDER_EXPIRED"
// @Failure 503 {object} response.ErrorResponse "PAYMENT_UNAVAILABLE"
// @Router /v1/orders/{order_no}/pay [post]
func (h *OrderHandler) Pay(c echo.Context) error {
	var req model.PayOrderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	p, err := h.uc.Pay(c.Request().Context(), c.Param("order_no"), access(c), req.PaymentMethod, locale.Parse(c.QueryParam("locale")))
	if err != nil {
		return err
	}
	return reply(c, model.PayOrderResponse{RedirectURL: p.RedirectURL})
}

// @Summary My orders
// @Tags Account
// @Produce json
// @Security BearerAuth
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 50)"
// @Param tab query string false "to_pay, to_ship, to_receive, completed or cancelled; all when empty"
// @Param q query string false "Order number or product name"
// @Success 200 {object} response.SuccessResponse{data=model.OrderListResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: unknown tab"
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/account/orders [get]
func (h *OrderHandler) ListMine(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	if limit > 50 {
		limit = 50
	}
	cu := middleware.CustomerFrom(c)
	list, more, counts, err := h.uc.ListMine(c.Request().Context(), entity.CustomerOrderFilter{
		CustomerID: cu.Subject.ID, Tab: entity.OrderTab(c.QueryParam("tab")), Query: c.QueryParam("q"),
		Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return reply(c, model.ToOrderListResponse(list, page, limit, more, counts))
}

// @Summary Confirm an order was received
// @Description The shopper confirms a shipped or delivered order arrived; it is then completed.
// @Tags Orders
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Success 200 {object} response.SuccessResponse{data=model.OrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION"
// @Router /v1/orders/{order_no}/complete [post]
func (h *OrderHandler) Complete(c echo.Context) error {
	o, err := h.uc.Complete(c.Request().Context(), c.Param("order_no"), access(c))
	if err != nil {
		return err
	}
	return reply(c, model.ToOrderResponse(o))
}
