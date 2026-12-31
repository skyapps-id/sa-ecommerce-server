// Package delivery serves the store's own deliveries (RFC 0023): the admin
// plans trips, the driver works through them on a phone, the shopper follows.
package delivery

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type DeliveryHandler struct {
	uc usecase.DeliveryUsecase
}

func NewDeliveryHandler(uc usecase.DeliveryUsecase) *DeliveryHandler { return &DeliveryHandler{uc: uc} }

func adminID(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }

// actor acts on every trip only when their role manages deliveries.
func actor(c echo.Context, perms ...string) usecase.TripActor {
	a := middleware.AdminFrom(c).Subject
	return usecase.TripActor{ID: a.ID, All: a.Can(append(perms, entity.PermDeliveryManage)...)}
}

func trip(c echo.Context, t *entity.DeliveryTrip, err error) error {
	if err != nil {
		return err
	}
	return response.OK(c, model.ToTripResponse(t))
}

// @Summary List drivers
// @Description Active ones first, by name.
// @Tags Admin Delivery
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.DriverResponse}
// @Router /v1/admin/drivers [get]
func (h *DeliveryHandler) Drivers(c echo.Context) error {
	rows, err := h.uc.Drivers(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToDriverResponses(rows))
}

// @Summary Users who can become a driver
// @Description Active users whose role may drive and who are no drivers yet.
// @Tags Admin Delivery
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.DriverCandidateResponse}
// @Router /v1/admin/drivers/candidates [get]
func (h *DeliveryHandler) Candidates(c echo.Context) error {
	rows, err := h.uc.Candidates(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToDriverCandidates(rows))
}

// @Summary Add a driver
// @Tags Admin Delivery
// @Accept json
// @Produce json
// @Param body body model.CreateDriverRequest true "Driver"
// @Success 201 {object} response.SuccessResponse{data=model.DriverResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 409 {object} response.ErrorResponse "DRIVER_EXISTS"
// @Router /v1/admin/drivers [post]
func (h *DeliveryHandler) AddDriver(c echo.Context) error {
	var req model.CreateDriverRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	d, err := h.uc.AddDriver(c.Request().Context(), entity.Driver{ID: req.UserID, Phone: req.Phone, Vehicle: req.Vehicle, PlateNo: req.PlateNo, BranchID: req.BranchID})
	if err != nil {
		return err
	}
	return response.Created(c, model.ToDriverResponse(d))
}

// @Summary Change a driver
// @Tags Admin Delivery
// @Accept json
// @Produce json
// @Param id path string true "Driver id"
// @Param body body model.UpdateDriverRequest true "Driver"
// @Success 200 {object} response.SuccessResponse{data=model.DriverResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "DRIVER_NOT_FOUND"
// @Router /v1/admin/drivers/{id} [put]
func (h *DeliveryHandler) UpdateDriver(c echo.Context) error {
	var req model.UpdateDriverRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	d, err := h.uc.UpdateDriver(c.Request().Context(), entity.Driver{ID: c.Param("id"), Phone: req.Phone, Vehicle: req.Vehicle,
		PlateNo: req.PlateNo, IsActive: req.IsActive, BranchID: req.BranchID})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToDriverResponse(d))
}

// @Summary Orders ready for a driver
// @Description Packed orders for the store's own courier, and ones a driver brought back; oldest first, at most 200.
// @Tags Admin Delivery
// @Produce json
// @Param q query string false "Order number, name or district"
// @Success 200 {object} response.SuccessResponse{data=model.ReadyOrdersResponse}
// @Router /v1/admin/delivery-trips/ready-orders [get]
func (h *DeliveryHandler) ReadyOrders(c echo.Context) error {
	rows, more, err := h.uc.ReadyOrders(c.Request().Context(), c.QueryParam("q"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToReadyOrders(rows, more))
}

// @Summary List delivery trips
// @Description Newest first.
// @Tags Admin Delivery
// @Produce json
// @Param status query []string false "Any of these statuses, comma separated; empty for all" Enums(assigned,on_road,done,cancelled) collectionFormat(csv)
// @Param driver_id query string false "Only this driver's"
// @Param cash_held query bool false "Only trips whose driver still holds cash"
// @Param q query string false "Trip or order number"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.TripListResponse}
// @Router /v1/admin/delivery-trips [get]
func (h *DeliveryHandler) Trips(c echo.Context) error {
	return h.list(c, c.QueryParam("driver_id"))
}

// @Summary My delivery trips
// @Description The signed-in driver's own, newest first.
// @Tags Driver
// @Produce json
// @Param status query []string false "Any of these statuses, comma separated; empty for all" Enums(assigned,on_road,done,cancelled) collectionFormat(csv)
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.TripListResponse}
// @Router /v1/admin/my-trips [get]
func (h *DeliveryHandler) MyTrips(c echo.Context) error { return h.list(c, adminID(c)) }

// @Summary My work as a driver
// @Description What is left to deliver, the cash to collect and to hand over, and the last seven days.
// @Tags Driver
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.DriverSummaryResponse}
// @Router /v1/admin/my-trips/summary [get]
func (h *DeliveryHandler) MySummary(c echo.Context) error {
	s, err := h.uc.DriverSummary(c.Request().Context(), adminID(c))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToDriverSummary(s))
}

func (h *DeliveryHandler) list(c echo.Context, driver string) error {
	page, limit := response.ParsePagination(c)
	rows, more, err := h.uc.Trips(c.Request().Context(), entity.TripFilter{Statuses: request.CSV[entity.TripStatus](c, "status"),
		DriverID: driver, CashHeld: c.QueryParam("cash_held") == "true", Query: c.QueryParam("q"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToTripList(rows, page, limit, more))
}

// @Summary One delivery trip
// @Description A driver only finds their own.
// @Tags Admin Delivery
// @Produce json
// @Param id path string true "Trip id"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Router /v1/admin/delivery-trips/{id} [get]
func (h *DeliveryHandler) Trip(c echo.Context) error {
	t, err := h.uc.Trip(c.Request().Context(), actor(c, entity.PermDeliveryDeposit), c.Param("id"))
	return trip(c, t, err)
}

// @Summary The way of a trip
// @Description Along the roads, from the driver (the store before they start) past the stops still to visit. Empty without a routing server, map pins or stops left.
// @Tags Admin Delivery
// @Produce json
// @Param id path string true "Trip id"
// @Success 200 {object} response.SuccessResponse{data=model.RouteResponse}
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Router /v1/admin/delivery-trips/{id}/route [get]
func (h *DeliveryHandler) Route(c echo.Context) error {
	r, err := h.uc.Route(c.Request().Context(), actor(c, entity.PermDeliveryDeposit), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToRoute(r))
}

// @Summary Plan a delivery trip
// @Tags Admin Delivery
// @Accept json
// @Produce json
// @Param body body model.TripRequest true "Trip"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "DRIVER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ORDER_IN_TRIP (details: order_no, trip), ORDER_NOT_DELIVERABLE (details: order_no), DRIVER_INACTIVE"
// @Router /v1/admin/delivery-trips [post]
func (h *DeliveryHandler) CreateTrip(c echo.Context) error { return h.save(c, "") }

// @Summary Change a trip that has not started
// @Description Replaces its driver, notes and orders.
// @Tags Admin Delivery
// @Accept json
// @Produce json
// @Param id path string true "Trip id"
// @Param body body model.TripRequest true "Trip"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND, DRIVER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE, ORDER_IN_TRIP, ORDER_NOT_DELIVERABLE, DRIVER_INACTIVE"
// @Router /v1/admin/delivery-trips/{id} [put]
func (h *DeliveryHandler) UpdateTrip(c echo.Context) error { return h.save(c, c.Param("id")) }

func (h *DeliveryHandler) save(c echo.Context, id string) error {
	var req model.TripRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	t, err := h.uc.SaveTrip(c.Request().Context(), adminID(c), id, entity.TripInput{DriverID: req.DriverID, Notes: req.Notes, OrderNos: req.OrderNos})
	return trip(c, t, err)
}

// @Summary Add an order to a trip that has not started
// @Description It becomes the last stop. Safe to repeat.
// @Tags Admin Delivery
// @Accept json
// @Produce json
// @Param id path string true "Trip id"
// @Param body body model.TripOrderRequest true "Order"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE, ORDER_IN_TRIP, ORDER_NOT_DELIVERABLE, DRIVER_INACTIVE"
// @Router /v1/admin/delivery-trips/{id}/orders [post]
func (h *DeliveryHandler) AddOrder(c echo.Context) error {
	var req model.TripOrderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	t, err := h.uc.AddOrder(c.Request().Context(), c.Param("id"), req.OrderNo)
	return trip(c, t, err)
}

// @Summary Cancel a trip that has not started
// @Description Its orders can be put on another trip.
// @Tags Admin Delivery
// @Produce json
// @Param id path string true "Trip id"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE"
// @Router /v1/admin/delivery-trips/{id}/cancel [post]
func (h *DeliveryHandler) CancelTrip(c echo.Context) error {
	t, err := h.uc.CancelTrip(c.Request().Context(), c.Param("id"))
	return trip(c, t, err)
}

// @Summary Start a trip
// @Description Its orders become SHIPPED and their shoppers are told.
// @Tags Driver
// @Produce json
// @Param id path string true "Trip id"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE, CANCEL_REQUEST_PENDING (details: order_no)"
// @Router /v1/admin/delivery-trips/{id}/start [post]
func (h *DeliveryHandler) Start(c echo.Context) error {
	t, err := h.uc.Start(c.Request().Context(), actor(c), c.Param("id"))
	return trip(c, t, err)
}

// @Summary Mark a stop on the map
// @Description For an address without a pin, or with a wrong one. Changes this order only, not the shopper's address book.
// @Tags Driver
// @Accept json
// @Produce json
// @Param id path string true "Trip id"
// @Param stop_id path string true "Stop id"
// @Param body body model.PinRequest true "Where it is"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE"
// @Router /v1/admin/delivery-trips/{id}/stops/{stop_id}/pin [put]
func (h *DeliveryHandler) Pin(c echo.Context) error {
	var req model.PinRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	t, err := h.uc.Pin(c.Request().Context(), actor(c), c.Param("id"), c.Param("stop_id"), entity.Point{Latitude: *req.Latitude, Longitude: *req.Longitude})
	return trip(c, t, err)
}

// @Summary Head to a stop
// @Description One at a time. The shopper sees the driver on the map from now on. Also tries a failed stop again.
// @Tags Driver
// @Produce json
// @Param id path string true "Trip id"
// @Param stop_id path string true "Stop id"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE"
// @Router /v1/admin/delivery-trips/{id}/stops/{stop_id}/heading [post]
func (h *DeliveryHandler) Head(c echo.Context) error {
	t, err := h.uc.Head(c.Request().Context(), actor(c), c.Param("id"), c.Param("stop_id"))
	return trip(c, t, err)
}

// @Summary Hand an order over
// @Description The order becomes DELIVERED. One to be paid at the door needs payment cash, or a QRIS payment before this. The trip ends by itself when every order was delivered.
// @Tags Driver
// @Accept json
// @Produce json
// @Param id path string true "Trip id"
// @Param stop_id path string true "Stop id"
// @Param body body model.ArriveRequest true "Who took it"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE, COD_UNPAID, COD_PAID: take no cash"
// @Router /v1/admin/delivery-trips/{id}/stops/{stop_id}/arrive [post]
func (h *DeliveryHandler) Arrive(c echo.Context) error {
	var req model.ArriveRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	t, err := h.uc.Arrive(c.Request().Context(), actor(c), c.Param("id"), c.Param("stop_id"), req.Input())
	return trip(c, t, err)
}

// @Summary Record a failed delivery
// @Tags Driver
// @Accept json
// @Produce json
// @Param id path string true "Trip id"
// @Param stop_id path string true "Stop id"
// @Param body body model.FailStopRequest true "Why"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE"
// @Router /v1/admin/delivery-trips/{id}/stops/{stop_id}/fail [post]
func (h *DeliveryHandler) Fail(c echo.Context) error {
	var req model.FailStopRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	t, err := h.uc.Fail(c.Request().Context(), actor(c), c.Param("id"), c.Param("stop_id"), req.Reason, req.Note)
	return trip(c, t, err)
}

// @Summary Take a cashless payment at the door
// @Description Returns the QR the shopper scans; asking again returns the same one while it is valid. The trip's cod_due becomes 0 once it is paid.
// @Tags Driver
// @Produce json
// @Param id path string true "Trip id"
// @Param stop_id path string true "Stop id"
// @Success 200 {object} response.SuccessResponse{data=model.DoorPaymentResponse}
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE, ORDER_INVALID_TRANSITION: already paid"
// @Failure 503 {object} response.ErrorResponse "PAYMENT_UNAVAILABLE"
// @Router /v1/admin/delivery-trips/{id}/stops/{stop_id}/qris [post]
func (h *DeliveryHandler) QRIS(c echo.Context) error {
	p, err := h.uc.QRIS(c.Request().Context(), actor(c), c.Param("id"), c.Param("stop_id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToDoorPayment(p))
}

// @Summary End a trip
// @Description Once every order was delivered or marked failed. Failed ones can go on another trip or be cancelled.
// @Tags Driver
// @Produce json
// @Param id path string true "Trip id"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE"
// @Router /v1/admin/delivery-trips/{id}/finish [post]
func (h *DeliveryHandler) Finish(c echo.Context) error {
	t, err := h.uc.Finish(c.Request().Context(), actor(c), c.Param("id"))
	return trip(c, t, err)
}

// @Summary Report where the driver is
// @Description Only by the trip's driver, while it is on the road. Only the latest position is kept.
// @Tags Driver
// @Accept json
// @Produce json
// @Param id path string true "Trip id"
// @Param body body model.PositionRequest true "Position"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE"
// @Router /v1/admin/delivery-trips/{id}/position [put]
func (h *DeliveryHandler) SetPosition(c echo.Context) error {
	var req model.PositionRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.SetPosition(c.Request().Context(), adminID(c), c.Param("id"),
		entity.DriverPosition{Latitude: *req.Latitude, Longitude: *req.Longitude, Accuracy: req.Accuracy}); err != nil {
		return err
	}
	return response.OKMessage(c, "saved")
}

// @Summary Take over the cash of a trip
// @Description Books all cash the driver still holds into an account, and a cash adjustment when the amount differs.
// @Tags Admin Delivery
// @Accept json
// @Produce json
// @Param id path string true "Trip id"
// @Param body body model.TripDepositRequest true "Deposit"
// @Success 200 {object} response.SuccessResponse{data=model.TripResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "TRIP_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "TRIP_INVALID_STATE: no cash to hand over"
// @Router /v1/admin/delivery-trips/{id}/deposit [post]
func (h *DeliveryHandler) Deposit(c echo.Context) error {
	var req model.TripDepositRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.Input()
	if err != nil {
		return err
	}
	t, err := h.uc.Deposit(c.Request().Context(), adminID(c), c.Param("id"), in)
	return trip(c, t, err)
}

// @Summary Who brings my order
// @Description For orders the store's own driver brings. The position is shared from the start of the trip until this order is finished, with its place in the trip, the map points of the other stops (never whose they are) and the way past the ones before it.
// @Tags Orders
// @Produce json
// @Security BearerAuth
// @Param order_no path string true "Order number"
// @Param X-Order-Token header string false "Guest access token"
// @Success 200 {object} response.SuccessResponse{data=model.OrderDriverStatusResponse}
// @Failure 404 {object} response.ErrorResponse "ORDER_NOT_FOUND"
// @Router /v1/orders/{order_no}/driver [get]
func (h *DeliveryHandler) OrderDriver(c echo.Context) error {
	access := usecase.OrderAccess{Token: c.Request().Header.Get("X-Order-Token")}
	if a := middleware.CustomerFrom(c); a != nil {
		access.CustomerID = a.Subject.ID
	}
	d, err := h.uc.DriverOf(c.Request().Context(), c.Param("order_no"), access)
	if err != nil {
		return err
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "private, no-store")
	return response.OK(c, model.ToOrderDriverStatus(d))
}
