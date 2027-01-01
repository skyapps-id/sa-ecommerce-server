package order

import (
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

// AdminOrderHandler is the admin's side of orders (RFC 0004 §4, M5).
type AdminOrderHandler struct {
	h *OrderHandler
	// courier is nil outside development.
	courier *shippingsandbox.Carrier
}

func NewAdminOrderHandler(h *OrderHandler, courier *shippingsandbox.Carrier) *AdminOrderHandler {
	return &AdminOrderHandler{h: h, courier: courier}
}

var wib = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
		return loc
	}
	return time.FixedZone("WIB", 7*3600)
}()

// day parses YYYY-MM-DD as the start of that day in WIB.
func day(field, v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.ParseInLocation("2006-01-02", v, wib)
	if err != nil {
		return time.Time{}, apperror.New(apperror.ValidationFailed, "invalid "+field).
			WithDetails(map[string]string{field: "format YYYY-MM-DD"})
	}
	return t, nil
}

func adminID(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }

// detail answers with the order as the admin sees it, pick-up place included.
func (a *AdminOrderHandler) detail(c echo.Context, o *entity.Order) error {
	out := model.ToAdminOrderResponse(o)
	if a.h.uc.CourierBookable(o) {
		out.NextActions = append(out.NextActions, model.ActionBookCourier)
	}
	if b := o.Booking; b != nil && b.Status == entity.BookingBooked {
		out.NextActions = append(out.NextActions, model.ActionCancelCourier)
	}
	if o.Booking.Open() {
		out.NextActions = append(out.NextActions, model.ActionRefreshCourier)
	}
	if s := o.Shipment; a.courier != nil && (o.ShippingProvider == "" || o.ShippingProvider == a.courier.Name()) && o.Status == entity.OrderShipped && s != nil &&
		s.TrackingNo != "" && s.CourierCode != entity.CourierStore {
		out.CourierSimulatorURL = a.courier.SimulatorURL(s.TrackingNo)
	} else if b := o.Booking; a.courier != nil && b != nil && b.Status == entity.BookingBooked && b.Provider == a.courier.Name() {
		out.CourierSimulatorURL = a.courier.SimulatorURL(b.TrackingNo)
	}
	if out.IsPickup {
		s, err := a.h.shipping.Settings(c.Request().Context(), o.BranchID)
		if err != nil {
			return err
		}
		out.OrderResponse = out.OrderResponse.WithPickup(s)
	}
	return response.OK(c, out)
}

// @Summary List orders (admin)
// @Tags Admin Orders
// @Produce json
// @Param status query []string false "Any of these statuses, comma separated; empty for all" Enums(PENDING_PAYMENT,PAID,CONFIRMED,PROCESSING,SHIPPED,DELIVERED,COMPLETED,EXPIRED,CANCELLED) collectionFormat(csv)
// @Param needs_refund query bool false "Only orders waiting for a refund"
// @Param cancel_requested query bool false "Only orders whose shopper asked to cancel and waits for an answer"
// @Param transfer_review query bool false "Only orders whose bank transfer waits to be checked"
// @Param customer_id query string false "Only this customer's orders"
// @Param q query string false "Order number, contact name, email, phone, tracking or invoice number, or the exact amount of a bank transfer"
// @Param from query string false "Placed on or after this day (YYYY-MM-DD, WIB)"
// @Param to query string false "Placed on or before this day (YYYY-MM-DD, WIB)"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderListResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Router /v1/admin/orders [get]
func (a *AdminOrderHandler) List(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	from, err := day("from", c.QueryParam("from"))
	if err != nil {
		return err
	}
	to, err := day("to", c.QueryParam("to"))
	if err != nil {
		return err
	}
	if !to.IsZero() {
		to = to.AddDate(0, 0, 1)
	}
	out, err := a.h.uc.AdminList(c.Request().Context(), entity.AdminOrderFilter{
		Statuses: request.CSV[entity.OrderStatus](c, "status"), NeedsRefund: c.QueryParam("needs_refund") == "true",
		CancelRequested: c.QueryParam("cancel_requested") == "true",
		TransferReview:  c.QueryParam("transfer_review") == "true",
		CustomerID:      c.QueryParam("customer_id"),
		Query:           c.QueryParam("q"), From: from, To: to, Page: page, Limit: limit,
	})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdminOrderListResponse(out, page, limit))
}

// @Summary Get an order (admin)
// @Tags Admin Orders
// @Produce json
// @Param order_no path string true "Order number"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Router /v1/admin/orders/{order_no} [get]
func (a *AdminOrderHandler) Get(c echo.Context) error {
	o, err := a.h.uc.AdminGet(c.Request().Context(), c.Param("order_no"))
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Start processing a paid order
// @Description PAID → PROCESSING: the order is being packed (or prepared for pick-up).
// @Tags Admin Orders
// @Produce json
// @Param order_no path string true "Order number"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION"
// @Router /v1/admin/orders/{order_no}/process [post]
func (a *AdminOrderHandler) Process(c echo.Context) error {
	o, err := a.h.uc.Process(c.Request().Context(), c.Param("order_no"), adminID(c))
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Ship an order
// @Description PROCESSING → SHIPPED with the courier's tracking number (optional for the store's own courier). Not for pick-up orders.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.ShipOrderRequest true "Tracking number"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: tracking_no"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION, CANCEL_REQUEST_PENDING"
// @Router /v1/admin/orders/{order_no}/ship [post]
func (a *AdminOrderHandler) Ship(c echo.Context) error {
	var req model.ShipOrderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.Ship(c.Request().Context(), c.Param("order_no"), adminID(c),
		usecase.ShipInput{TrackingNo: req.TrackingNo, Note: req.Note})
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Book a courier
// @Description Asks the shipping provider's courier to collect a packed order. The order becomes SHIPPED by itself when the courier reports the pick-up. After COURIER_UNAVAILABLE it is not known whether it was booked: calling again finds out and never books twice.
// @Tags Admin Orders
// @Produce json
// @Param order_no path string true "Order number"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION, COURIER_BOOKED, COURIER_NOT_BOOKABLE, COURIER_REFUSED: details.reason is the provider's own text"
// @Failure 503 {object} response.ErrorResponse "COURIER_UNAVAILABLE"
// @Router /v1/admin/orders/{order_no}/courier [post]
func (a *AdminOrderHandler) BookCourier(c echo.Context) error {
	o, err := a.h.uc.BookCourier(c.Request().Context(), c.Param("order_no"), adminID(c))
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Cancel the booked courier
// @Description Before the parcel is collected. The order stays in PROCESSING and another courier can be booked.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.CancelCourierRequest true "Reason"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: reason"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION, COURIER_NOT_BOOKABLE, COURIER_REFUSED"
// @Failure 503 {object} response.ErrorResponse "COURIER_UNAVAILABLE"
// @Router /v1/admin/orders/{order_no}/courier/cancel [post]
func (a *AdminOrderHandler) CancelCourier(c echo.Context) error {
	var req model.CancelCourierRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.CancelCourier(c.Request().Context(), c.Param("order_no"), adminID(c), req.Reason)
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Ask the courier for news
// @Description Reads the parcel's progress from the shipping provider now, instead of waiting for its callback.
// @Tags Admin Orders
// @Produce json
// @Param order_no path string true "Order number"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION, COURIER_NOT_BOOKABLE, COURIER_REFUSED"
// @Failure 503 {object} response.ErrorResponse "COURIER_UNAVAILABLE"
// @Router /v1/admin/orders/{order_no}/courier/refresh [post]
func (a *AdminOrderHandler) RefreshCourier(c echo.Context) error {
	o, err := a.h.uc.RefreshCourier(c.Request().Context(), c.Param("order_no"))
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Correct the tracking number
// @Description Only while the order is shipped.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.UpdateTrackingRequest true "Tracking number"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: tracking_no"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION"
// @Router /v1/admin/orders/{order_no}/shipment [put]
func (a *AdminOrderHandler) UpdateTracking(c echo.Context) error {
	var req model.UpdateTrackingRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.UpdateTracking(c.Request().Context(), c.Param("order_no"), adminID(c), req.TrackingNo)
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Report a step of a store delivery
// @Description Where the parcel is, for orders the store's own courier carries: nobody else reports those. Other couriers report through their webhook. Shown to the shopper.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.TrackShipmentRequest true "Step"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION"
// @Router /v1/admin/orders/{order_no}/shipment/events [post]
func (a *AdminOrderHandler) Track(c echo.Context) error {
	var req model.TrackShipmentRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.Track(c.Request().Context(), c.Param("order_no"), adminID(c),
		usecase.TrackInput{Status: req.Status, Location: req.Location, Note: req.Note})
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Mark an order delivered
// @Description SHIPPED → DELIVERED, or a pick-up order collected (PROCESSING → DELIVERED). It completes by itself after 3 days.
// @Tags Admin Orders
// @Produce json
// @Param order_no path string true "Order number"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION, CANCEL_REQUEST_PENDING"
// @Router /v1/admin/orders/{order_no}/deliver [post]
func (a *AdminOrderHandler) Deliver(c echo.Context) error {
	o, err := a.h.uc.Deliver(c.Request().Context(), c.Param("order_no"), adminID(c))
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Cancel an order (admin)
// @Description Unpaid: the reservation is released. Paid or processing: the order is flagged for a refund, and the items go back on hand when restock is true.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.AdminCancelOrderRequest true "Reason"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: reason"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION"
// @Router /v1/admin/orders/{order_no}/cancel [post]
func (a *AdminOrderHandler) Cancel(c echo.Context) error {
	var req model.AdminCancelOrderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.AdminCancel(c.Request().Context(), c.Param("order_no"), adminID(c),
		usecase.AdminCancelInput{Reason: req.Reason, Restock: req.Restock})
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Approve a shopper's cancel request
// @Description Cancels the order with the shopper's reason and flags it for a refund; the items go back on hand when restock is true.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.ApproveCancelRequest true "What happens to the stock"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION: no request waiting"
// @Router /v1/admin/orders/{order_no}/cancel-request/approve [post]
func (a *AdminOrderHandler) ApproveCancel(c echo.Context) error {
	var req model.ApproveCancelRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.ApproveCancel(c.Request().Context(), c.Param("order_no"), adminID(c), req.Restock)
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Refuse a shopper's cancel request
// @Description The order goes on and the shopper reads the reason. They cannot ask again.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.RejectCancelRequest true "Why, shown to the shopper"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: reason"
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION: no request waiting"
// @Router /v1/admin/orders/{order_no}/cancel-request/reject [post]
func (a *AdminOrderHandler) RejectCancel(c echo.Context) error {
	var req model.RejectCancelRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	o, err := a.h.uc.RejectCancel(c.Request().Context(), c.Param("order_no"), adminID(c), req.Reason)
	if err != nil {
		return err
	}
	return a.detail(c, o)
}

// @Summary Mark a refund done
// @Description Books the money that went back, from an account or at the gateway (taken off a later payout), and clears the "needs refund" flag.
// @Tags Admin Orders
// @Accept json
// @Produce json
// @Param order_no path string true "Order number"
// @Param body body model.RefundDoneRequest true "How it was refunded"
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED, REFUND_EXCEEDS_PAID"
// @Success 200 {object} response.SuccessResponse{data=model.AdminOrderResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_INVALID_TRANSITION: no refund pending; REFUND_ACCOUNT_REQUIRED: via account before the shopper gave a usable bank account"
// @Router /v1/admin/orders/{order_no}/refund-done [post]
func (a *AdminOrderHandler) RefundDone(c echo.Context) error {
	var req model.RefundDoneRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	o, err := a.h.uc.RefundDone(c.Request().Context(), c.Param("order_no"), adminID(c), in)
	if err != nil {
		return err
	}
	return a.detail(c, o)
}
