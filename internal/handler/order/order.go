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
	reviews  usecase.ReviewUsecase
}

func NewOrderHandler(uc usecase.OrderUsecase, shipping usecase.ShippingUsecase, reviews usecase.ReviewUsecase) *OrderHandler {
	return &OrderHandler{uc: uc, shipping: shipping, reviews: reviews}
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
	reviews, enabled, err := h.reviews.OfOrders(ctx, *o)
	if err != nil {
		return err
	}
	out := model.ToOrderResponse(o).WithReviews(o, reviews, enabled)
	if out.IsPickup {
		s, err := h.shipping.Settings(ctx, o.BranchID)
		if err != nil {
			return err
		}
		out = out.WithPickup(s)
	}
	return reply(c, out)
}

// @Summary Get an ordered item as it was bought
// @Description The product page as it was when the order was placed, with the price paid, and what the product costs now (live; null when it is no longer sold).
// @Tags Orders
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param variant_id path string true "Variant of the item"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Success 200 {object} response.SuccessResponse{data=model.OrderedItemResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND, also when the order has no such item"
// @Router /v1/orders/{order_no}/items/{variant_id} [get]
func (h *OrderHandler) Item(c echo.Context) error {
	out, err := h.uc.OrderedItem(c.Request().Context(), c.Param("order_no"), access(c), c.Param("variant_id"))
	if err != nil {
		return err
	}
	return reply(c, model.ToOrderedItemResponse(out, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Follow an order's changes
// @Description A server-sent event stream: a "change" event each time the order's status, payment, shipment or cancel request changes. It carries no data; read the order again. The stream ends by itself after half an hour, and the browser reconnects.
// @Tags Orders
// @Produce text/event-stream
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Success 200 {string} string "event: change"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Router /v1/orders/{order_no}/events [get]
func (h *OrderHandler) Events(c echo.Context) error {
	ctx := c.Request().Context()
	changes, stop, err := h.uc.Watch(ctx, c.Param("order_no"), access(c))
	if err != nil {
		return err
	}
	defer stop()
	return streamChanges(c, changes)
}

// @Summary Cancel an order, or ask to
// @Description Unpaid: cancelled, the stock goes back. Paid but not processed: cancelled and flagged for a refund. Being packed (PROCESSING): the order keeps its status and gets a pending cancel_request for the store to answer; the store may refuse once, and that is final. Later it can no longer be cancelled. reason and refund_account are required once the order is paid.
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Param body body model.CancelOrderRequest false "Why"
// @Success 200 {object} response.SuccessResponse{data=model.OrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: reason"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION, CANCEL_REQUEST_REJECTED or REFUND_ACCOUNT_REQUIRED"
// @Router /v1/orders/{order_no}/cancel [post]
func (h *OrderHandler) Cancel(c echo.Context) error {
	var req model.CancelOrderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := h.uc.Cancel(c.Request().Context(), c.Param("order_no"), access(c), req.ToInput())
	if err != nil {
		return err
	}
	return reply(c, model.ToOrderResponse(o))
}

// @Summary Say where a refund goes
// @Description While the order waits for a refund, or for the store to answer a cancel request. It can be corrected until the money was sent.
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Param body body model.RefundAccountRequest true "A saved bank account, or a new one"
// @Success 200 {object} response.SuccessResponse{data=model.OrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND or BANK_ACCOUNT_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION: no refund pending"
// @Router /v1/orders/{order_no}/refund-account [put]
func (h *OrderHandler) SetRefundAccount(c echo.Context) error {
	var req model.RefundAccountRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := h.uc.SetRefundAccount(c.Request().Context(), c.Param("order_no"), access(c), req.ToInput())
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
	reviews, enabled, err := h.reviews.OfOrders(c.Request().Context(), list...)
	if err != nil {
		return err
	}
	out := model.ToOrderListResponse(list, page, limit, more, counts)
	for i := range list {
		out.List[i] = out.List[i].WithReviews(&list[i], reviews, enabled)
	}
	return reply(c, out)
}

// @Summary Confirm an order was received
// @Description The shopper confirms a delivered order arrived; it is then completed.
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

// @Summary Review an ordered item
// @Description Adds the shopper's review of an item, or changes it. Only once the order is completed and while the store has reviews on.
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param variant_id path string true "Variant of the item"
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Param body body model.WriteReviewRequest true "Stars and comment"
// @Success 200 {object} response.SuccessResponse{data=model.OrderReviewResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND, also when the order has no such item"
// @Failure 409 {object} response.ErrorResponse "REVIEW_NOT_ALLOWED"
// @Router /v1/orders/{order_no}/items/{variant_id}/review [put]
func (h *OrderHandler) Review(c echo.Context) error {
	var req model.WriteReviewRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	r, err := h.reviews.Write(c.Request().Context(), c.Param("order_no"), access(c),
		usecase.ReviewInput{VariantID: c.Param("variant_id"), Rating: req.Rating, Comment: req.Comment})
	if err != nil {
		return err
	}
	return reply(c, model.ToOrderReviewResponse(r))
}
