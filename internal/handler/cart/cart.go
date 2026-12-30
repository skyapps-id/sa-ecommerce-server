// Package cart serves the shopper's cart (RFC 0004 §3). A guest sends the
// cart token as X-Cart-Token; a signed-in customer also sends the bearer
// token, which merges that guest cart into the account's.
package cart

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

// TokenHeader carries a guest cart's token, from the front server only.
const TokenHeader = "X-Cart-Token"

type CartHandler struct {
	uc usecase.CartUsecase
}

func NewCartHandler(uc usecase.CartUsecase) *CartHandler {
	return &CartHandler{uc: uc}
}

func owner(c echo.Context) usecase.CartOwner {
	o := usecase.CartOwner{Token: c.Request().Header.Get(TokenHeader)}
	if a := middleware.CustomerFrom(c); a != nil {
		o.CustomerID = a.Subject.ID
	}
	return o
}

func reply(c echo.Context, v any) error {
	// A cart is personal: never let a cache keep it.
	c.Response().Header().Set(echo.HeaderCacheControl, "private, no-store")
	return response.OK(c, v)
}

// @Summary Current cart
// @Description Never creates a cart. Prices and stock are read now; lines that cannot be bought carry a problem. With both a bearer token and X-Cart-Token, the guest cart is merged into the account's.
// @Tags Cart
// @Produce json
// @Security BearerAuth
// @Param X-Cart-Token header string false "Guest cart token"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.CartResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/carts/current [get]
func (h *CartHandler) Get(c echo.Context) error {
	out, err := h.uc.Get(c.Request().Context(), owner(c))
	if err != nil {
		return err
	}
	return reply(c, model.ToCartResponse(out, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Add to cart
// @Description Adds to what the cart holds of the variant. Without a cart, a guest cart is created and its token returned once.
// @Tags Cart
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param X-Cart-Token header string false "Guest cart token"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Param body body model.CartAddRequest true "Variant and quantity"
// @Success 200 {object} response.SuccessResponse{data=model.CartResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse "VARIANT_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "OUT_OF_STOCK (details: available, in_cart) or CART_FULL"
// @Router /v1/carts/current/items [post]
func (h *CartHandler) AddItem(c echo.Context) error {
	var req model.CartAddRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.AddItem(c.Request().Context(), owner(c), req.VariantID, req.Quantity)
	if err != nil {
		return err
	}
	return reply(c, model.ToCartResponse(out, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Set a cart item's quantity
// @Description 0 removes the item. Lowering is always allowed; raising is checked against stock.
// @Tags Cart
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param X-Cart-Token header string false "Guest cart token"
// @Param variant_id path string true "Variant ID"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Param body body model.CartSetRequest true "Quantity"
// @Success 200 {object} response.SuccessResponse{data=model.CartResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse "VARIANT_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "OUT_OF_STOCK or CART_FULL"
// @Router /v1/carts/current/items/{variant_id} [put]
func (h *CartHandler) SetItem(c echo.Context) error {
	var req model.CartSetRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SetItem(c.Request().Context(), owner(c), c.Param("variant_id"), req.Quantity)
	if err != nil {
		return err
	}
	return reply(c, model.ToCartResponse(out, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Set a cart item's note
// @Description What the shopper asks of the product; copied to the order. Empty removes it.
// @Tags Cart
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param X-Cart-Token header string false "Guest cart token"
// @Param variant_id path string true "Variant ID"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Param body body model.CartNoteRequest true "Note"
// @Success 200 {object} response.SuccessResponse{data=model.CartResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse "VARIANT_NOT_FOUND: not in the cart"
// @Router /v1/carts/current/items/{variant_id}/note [put]
func (h *CartHandler) SetNote(c echo.Context) error {
	var req model.CartNoteRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SetNote(c.Request().Context(), owner(c), c.Param("variant_id"), req.Note)
	if err != nil {
		return err
	}
	return reply(c, model.ToCartResponse(out, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Remove a cart item
// @Tags Cart
// @Produce json
// @Security BearerAuth
// @Param X-Cart-Token header string false "Guest cart token"
// @Param variant_id path string true "Variant ID"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.CartResponse}
// @Router /v1/carts/current/items/{variant_id} [delete]
func (h *CartHandler) RemoveItem(c echo.Context) error {
	out, err := h.uc.SetItem(c.Request().Context(), owner(c), c.Param("variant_id"), 0)
	if err != nil {
		return err
	}
	return reply(c, model.ToCartResponse(out, locale.Parse(c.QueryParam("locale"))))
}
