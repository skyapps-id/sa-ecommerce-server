// Package checkout turns the cart into an order (RFC 0004 §4). Like the cart,
// it takes the guest's X-Cart-Token and/or the customer's bearer token from
// the front server.
package checkout

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

const (
	cartTokenHeader   = "X-Cart-Token"
	idempotencyHeader = "Idempotency-Key"
)

type CheckoutHandler struct {
	orders usecase.OrderUsecase
}

func NewCheckoutHandler(orders usecase.OrderUsecase) *CheckoutHandler {
	return &CheckoutHandler{orders: orders}
}

func owner(c echo.Context) usecase.CartOwner {
	o := usecase.CartOwner{Token: c.Request().Header.Get(cartTokenHeader)}
	if a := middleware.CustomerFrom(c); a != nil {
		o.CustomerID = a.Subject.ID
	}
	return o
}

func private(c echo.Context) {
	c.Response().Header().Set(echo.HeaderCacheControl, "private, no-store")
}

// @Summary Delivery options for the cart
// @Description Prices every way to deliver the cart: provider couriers the store offers, the store's own courier inside its areas, and pick-up. Without an address only pick-up is quoted. The cart is split by the branch that ships each item, nearly always one: every group is one order with its own delivery. Each option carries the total of the whole checkout with that option, the other groups as selected, promotions and the vouchers given.
// @Tags Checkout
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param X-Cart-Token header string false "Guest cart token"
// @Param locale query string false "Language of promotion names: id (default) or en" Enums(id, en)
// @Param body body model.CheckoutQuoteRequest true "Saved address id (signed in) or a typed address; empty for pick-up"
// @Success 200 {object} response.SuccessResponse{data=model.CheckoutQuoteResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse "ADDRESS_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "CART_EMPTY or CART_NOT_READY"
// @Router /v1/checkout/quote [post]
func (h *CheckoutHandler) Quote(c echo.Context) error {
	var req model.CheckoutQuoteRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	ctx := c.Request().Context()
	q, err := h.orders.Quote(ctx, owner(c), req.Destination(), req.VoucherCodes, req.Choices())
	if err != nil {
		return err
	}
	private(c)
	return response.OK(c, model.ToCheckoutQuoteResponse(q, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Payment methods
// @Description What the shopper can pick from at checkout. Empty when the gateway asks on its own page.
// @Tags Checkout
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.PaymentOptionsResponse}
// @Router /v1/checkout/payment-methods [get]
func (h *CheckoutHandler) PaymentMethods(c echo.Context) error {
	return response.OK(c, model.ToPaymentOptionsResponse(h.orders.PaymentOptions(c.Request().Context())))
}

// @Summary Place the order
// @Description Re-prices everything on the server, reserves the stock, empties the cart and starts one payment. Items that ship from different branches become an order each. The same Idempotency-Key returns the same orders instead of new ones.
// @Tags Checkout
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param X-Cart-Token header string false "Guest cart token"
// @Param Idempotency-Key header string true "16 to 100 letters, digits, - or _; one per checkout attempt"
// @Param locale query string false "Language of the page after paying: id (default) or en" Enums(id, en)
// @Param body body model.PlaceOrderRequest true "Contact, destination, delivery choice and the total shown"
// @Success 200 {object} response.SuccessResponse{data=model.PlaceOrderResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse "ADDRESS_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "CART_EMPTY, CART_NOT_READY, PRICE_CHANGED (details: total), BRANCH_CHANGED (quote again), SHIPPING_UNAVAILABLE (details: branch_id), COD_UNAVAILABLE, OUT_OF_STOCK (details: variant_id), PROMOTION_USED_UP (details: promotion, code) or IDEMPOTENCY_CONFLICT"
// @Failure 422 {object} response.ErrorResponse "ADDRESS_PIN_REQUIRED (details: address_id): the saved address has no map pin"
// @Router /v1/checkout/orders [post]
func (h *CheckoutHandler) Place(c echo.Context) error {
	var req model.PlaceOrderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.Input()
	if err != nil {
		return err
	}
	in.Owner = owner(c)
	in.IdempotencyKey = c.Request().Header.Get(idempotencyHeader)
	in.Locale = locale.Parse(c.QueryParam("locale"))
	placed, err := h.orders.Place(c.Request().Context(), in)
	if err != nil {
		return err
	}
	private(c)
	return response.OK(c, model.ToPlaceOrderResponse(placed))
}
