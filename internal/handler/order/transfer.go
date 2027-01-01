package order

import (
	"net/http"

	"github.com/labstack/echo/v4"

	handlermedia "sa-ecommerce/server/internal/handler/media"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	_ "sa-ecommerce/server/internal/pkg/response" // swag
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/media"
)

// @Summary Send proof of a bank transfer
// @Description For an order paid by bank transfer. It then waits for the store to check its account and no longer expires. Sending it again replaces the picture. JPEG, PNG or WebP, at most 5 MB.
// @Tags Orders
// @Accept multipart/form-data
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param X-Order-Token header string false "The order's access token (guest)"
// @Param proof formData file true "Picture of the transfer"
// @Param sender_name formData string false "Name on the account it was sent from"
// @Success 200 {object} response.SuccessResponse{data=model.OrderResponse}
// @Failure 400 {object} response.ErrorResponse "IMAGE_INVALID or VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION or ORDER_EXPIRED"
// @Router /v1/orders/{order_no}/transfer [post]
func (h *OrderHandler) SubmitTransfer(c echo.Context) error {
	data, err := handlermedia.ReadImage(c, "proof")
	if err != nil {
		return err
	}
	kind, err := media.CheckImage(data)
	if err != nil {
		return err
	}
	o, err := h.uc.SubmitTransfer(c.Request().Context(), c.Param("order_no"), access(c),
		usecase.TransferProof{SenderName: c.FormValue("sender_name"), ContentType: kind, Image: data})
	if err != nil {
		return err
	}
	return reply(c, model.ToOrderResponse(o))
}

// @Summary Picture of a bank transfer
// @Tags Admin Orders
// @Produce image/jpeg,image/png,image/webp
// @Param order_no path string true "Order number"
// @Success 200 {file} file
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND or NOT_FOUND"
// @Router /v1/admin/orders/{order_no}/transfer/proof [get]
func (a *AdminOrderHandler) TransferProof(c echo.Context) error {
	kind, image, err := a.h.uc.TransferProof(c.Request().Context(), c.Param("order_no"))
	if err != nil {
		return err
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "private, no-store")
	c.Response().Header().Set(echo.HeaderXContentTypeOptions, "nosniff")
	return c.Blob(http.StatusOK, kind, image)
}

// @Summary Record that a bank transfer arrived
// @Description Pays the order, straight into the bank account. With another amount than was asked, the order's discount takes the difference; what is beyond the full bill is booked as other income.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.ReceiveTransferRequest false "What arrived"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: amount"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION"
// @Router /v1/admin/orders/{order_no}/transfer/receive [post]
func (a *AdminOrderHandler) ReceiveTransfer(c echo.Context) error {
	var req model.ReceiveTransferRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	amount, err := req.Value()
	if err != nil {
		return err
	}
	o, err := a.h.uc.ReceiveTransfer(c.Request().Context(), c.Param("order_no"), adminID(c), amount)
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Say a bank transfer was not found
// @Description The shopper reads the reason, gets new time to pay and may send proof again.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.RejectTransferRequest true "Why, shown to the shopper"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: reason"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION"
// @Router /v1/admin/orders/{order_no}/transfer/reject [post]
func (a *AdminOrderHandler) RejectTransfer(c echo.Context) error {
	var req model.RejectTransferRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.RejectTransfer(c.Request().Context(), c.Param("order_no"), adminID(c), req.Reason)
	if err != nil {
		return err
	}
	return a.detail(c, o)
}
