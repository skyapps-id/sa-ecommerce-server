package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type DriverResponse struct {
	// ID is the dashboard user's.
	ID       string `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Vehicle  string `json:"vehicle" enums:"motorcycle,car,van"`
	PlateNo  string `json:"plate_no" example:"B 1234 XYZ"`
	IsActive bool   `json:"is_active"`
	// OpenTrips are assigned or on the road; 0 inside a trip.
	OpenTrips int `json:"open_trips"`
	// Only this branch's orders go on their trips.
	BranchID   string `json:"branch_id"`
	BranchName string `json:"branch_name" example:"Cabang Bandung"`
}

func ToDriverResponse(d *entity.Driver) DriverResponse {
	return DriverResponse{ID: d.ID, Name: d.Name, Email: d.Email, Phone: d.Phone, Vehicle: d.Vehicle, PlateNo: d.PlateNo,
		IsActive: d.IsActive, OpenTrips: d.OpenTrips, BranchID: d.BranchID, BranchName: d.BranchName}
}

func ToDriverResponses(rows []entity.Driver) []DriverResponse {
	out := make([]DriverResponse, len(rows))
	for i := range rows {
		out[i] = ToDriverResponse(&rows[i])
	}
	return out
}

type DriverCandidateResponse struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func ToDriverCandidates(rows []entity.Driver) []DriverCandidateResponse {
	out := make([]DriverCandidateResponse, len(rows))
	for i, d := range rows {
		out[i] = DriverCandidateResponse{ID: d.ID, Name: d.Name, Email: d.Email}
	}
	return out
}

type CreateDriverRequest struct {
	// UserID is an active dashboard user whose role may drive.
	UserID  string `json:"user_id" validate:"required,uuid"`
	Phone   string `json:"phone" validate:"required,max=20" example:"081234567890"`
	Vehicle string `json:"vehicle" validate:"required,oneof=motorcycle car van" enums:"motorcycle,car,van"`
	PlateNo string `json:"plate_no" validate:"max=15" example:"B 1234 XYZ"`
	// BranchID must be one the user reaches; empty takes the branch chosen in the dashboard.
	BranchID string `json:"branch_id" validate:"omitempty,uuid"`
}

type UpdateDriverRequest struct {
	Phone   string `json:"phone" validate:"required,max=20"`
	Vehicle string `json:"vehicle" validate:"required,oneof=motorcycle car van" enums:"motorcycle,car,van"`
	PlateNo string `json:"plate_no" validate:"max=15"`
	// BranchID can change only without open trips and cash; empty keeps it.
	BranchID string `json:"branch_id" validate:"omitempty,uuid"`
	IsActive bool   `json:"is_active"`
}

type TripItemResponse struct {
	ProductName  string  `json:"product_name"`
	VariantLabel string  `json:"variant_label"`
	ImageURL     *string `json:"image_url"`
	Quantity     int     `json:"quantity"`
}

// TripOrderResponse is a parcel as its driver needs it.
type TripOrderResponse struct {
	OrderNo         string                `json:"order_no"`
	Status          string                `json:"status"`
	ContactName     string                `json:"contact_name"`
	Phone           string                `json:"phone"`
	Address         *OrderAddressResponse `json:"address"`
	ShippingEtd     string                `json:"shipping_etd"`
	Total           string                `json:"total" example:"168000"`
	TotalWeightGram int                   `json:"total_weight_gram"`
	Note            string                `json:"note"`
	IsCOD           bool                  `json:"is_cod"`
	// CODDue is what to collect at the door; "0" once paid.
	CODDue    string             `json:"cod_due" example:"168000"`
	Items     []TripItemResponse `json:"items"`
	CreatedAt time.Time          `json:"created_at"`
	// FailedBefore: a driver already tried to deliver it.
	FailedBefore bool `json:"failed_before"`
}

func codDue(o *entity.Order) string {
	if o.Owes() && o.AwaitsPayment() {
		return money.String(o.Total)
	}
	return "0"
}

func ToTripOrder(o *entity.Order) TripOrderResponse {
	out := TripOrderResponse{OrderNo: o.OrderNo, Status: string(o.Status), ContactName: o.ContactName, Phone: o.Phone,
		Address: toOrderAddress(o.Address), ShippingEtd: o.ShippingEtd, Total: money.String(o.Total), TotalWeightGram: o.TotalWeightGram,
		Note: o.Note, IsCOD: o.COD, CODDue: codDue(o), Items: make([]TripItemResponse, len(o.Items)), CreatedAt: o.CreatedAt,
		FailedBefore: o.BroughtBack()}
	for i, it := range o.Items {
		out.Items[i] = TripItemResponse{ProductName: it.ProductName, VariantLabel: it.VariantLabel, ImageURL: it.ImageURL, Quantity: it.Quantity}
	}
	return out
}

type ReadyOrdersResponse struct {
	List []TripOrderResponse `json:"list"`
	// HasMore: only the oldest are listed; search for the others.
	HasMore bool `json:"has_more"`
}

func ToReadyOrders(rows []entity.Order, more bool) ReadyOrdersResponse {
	out := ReadyOrdersResponse{List: make([]TripOrderResponse, len(rows)), HasMore: more}
	for i := range rows {
		out.List[i] = ToTripOrder(&rows[i])
	}
	return out
}

type TripStopResponse struct {
	ID     string `json:"id"`
	Seq    int    `json:"seq"`
	Status string `json:"status" enums:"pending,heading,delivered,failed"`
	// FailReason is empty unless it failed.
	FailReason   string            `json:"fail_reason" enums:"not_home,wrong_address,refused,unreachable,other"`
	Note         string            `json:"note"`
	ReceiverName string            `json:"receiver_name"`
	PhotoURL     string            `json:"photo_url"`
	FinishedAt   *time.Time        `json:"finished_at"`
	Order        TripOrderResponse `json:"order"`
}

type DriverPositionResponse struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	// Accuracy is in metres.
	Accuracy  float64   `json:"accuracy"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toPosition(p *entity.DriverPosition) *DriverPositionResponse {
	if p == nil {
		return nil
	}
	return &DriverPositionResponse{Latitude: p.Latitude, Longitude: p.Longitude, Accuracy: p.Accuracy, UpdatedAt: p.UpdatedAt}
}

type TripResponse struct {
	ID             string         `json:"id"`
	Number         string         `json:"number" example:"JLN-2026-00001"`
	Status         string         `json:"status" enums:"assigned,on_road,done,cancelled"`
	Driver         DriverResponse `json:"driver"`
	BranchID       string         `json:"branch_id"`
	BranchName     string         `json:"branch_name"`
	Notes          string         `json:"notes"`
	CreatedAt      time.Time      `json:"created_at"`
	StartedAt      *time.Time     `json:"started_at"`
	FinishedAt     *time.Time     `json:"finished_at"`
	StopCount      int            `json:"stop_count"`
	DeliveredCount int            `json:"delivered_count"`
	FailedCount    int            `json:"failed_count"`
	// CashCollected was taken at the doors; CashHeld is not handed over yet.
	CashCollected string `json:"cash_collected"`
	CashHeld      string `json:"cash_held"`
	// Stops and Position are empty in lists.
	Stops    []TripStopResponse      `json:"stops"`
	Position *DriverPositionResponse `json:"position"`
}

func ToTripResponse(t *entity.DeliveryTrip) TripResponse {
	out := TripResponse{ID: t.ID, Number: t.Number, Status: string(t.Status), Driver: ToDriverResponse(&t.Driver), BranchID: t.BranchID, BranchName: t.BranchName, Notes: t.Notes,
		CreatedAt: t.CreatedAt, StartedAt: t.StartedAt, FinishedAt: t.FinishedAt, StopCount: t.StopCount,
		DeliveredCount: t.DeliveredCount, FailedCount: t.FailedCount, CashCollected: money.String(t.Cash.Collected),
		CashHeld: money.String(t.Cash.Held), Stops: []TripStopResponse{}, Position: toPosition(t.Position)}
	for _, s := range t.Stops {
		if s.Order == nil {
			continue
		}
		out.Stops = append(out.Stops, TripStopResponse{ID: s.ID, Seq: s.Seq, Status: string(s.Status), FailReason: s.FailReason,
			Note: s.Note, ReceiverName: s.ReceiverName, PhotoURL: s.PhotoURL, FinishedAt: s.FinishedAt, Order: ToTripOrder(s.Order)})
	}
	return out
}

type RouteResponse struct {
	// Store is its [longitude, latitude], also without a line; null when it has no pin.
	Store []float64 `json:"store"`
	// Line is [longitude, latitude] of every bend, for GeoJSON; empty when there is no way to show.
	Line [][]float64 `json:"line"`
	// FromStore: it starts at the store, as the driver has not left or is outside the map's roads.
	FromStore bool `json:"from_store"`
	// Metres and seconds.
	Distance float64            `json:"distance"`
	Duration float64            `json:"duration"`
	Legs     []RouteLegResponse `json:"legs"`
	// Passed is the way already driven, up to the driver; empty before the start.
	Passed [][]float64 `json:"passed"`
}

type RouteLegResponse struct {
	// StopID is where this leg ends.
	StopID   string  `json:"stop_id"`
	Distance float64 `json:"distance"`
	Duration float64 `json:"duration"`
}

func lngLats(line []entity.Point) [][]float64 {
	out := make([][]float64, len(line))
	for i, p := range line {
		out[i] = []float64{p.Longitude, p.Latitude}
	}
	return out
}

func ToRoute(r *entity.Route) RouteResponse {
	out := RouteResponse{Line: lngLats(r.Line), Passed: lngLats(r.Passed), FromStore: r.FromStore, Distance: r.Distance, Duration: r.Duration, Legs: make([]RouteLegResponse, len(r.Legs))}
	if r.Store != nil {
		out.Store = []float64{r.Store.Longitude, r.Store.Latitude}
	}
	for i, l := range r.Legs {
		out.Legs[i] = RouteLegResponse(l)
	}
	return out
}

type DriverSummaryResponse struct {
	// Branch the driver works for; empty when the store has only one.
	Branch string `json:"branch" example:"Cabang Bandung"`
	// Remaining stops of open trips; ToCollect is the cash on delivery there.
	Remaining int    `json:"remaining"`
	ToCollect string `json:"to_collect" example:"295000"`
	// CashHeld is not handed over to the store yet.
	CashHeld string `json:"cash_held" example:"161000"`
	// Days are the last seven, oldest first; the last is today.
	Days []DriverDayResponse `json:"days"`
}

type DriverDayResponse struct {
	Date      string `json:"date" example:"2026-12-31"`
	Delivered int    `json:"delivered"`
	Failed    int    `json:"failed"`
}

func ToDriverSummary(s *entity.DriverSummary) DriverSummaryResponse {
	out := DriverSummaryResponse{Branch: s.Branch, Remaining: s.Remaining, ToCollect: money.String(s.ToCollect), CashHeld: money.String(s.CashHeld),
		Days: make([]DriverDayResponse, len(s.Days))}
	for i, d := range s.Days {
		out.Days[i] = DriverDayResponse{Date: d.Date.Format(time.DateOnly), Delivered: d.Delivered, Failed: d.Failed}
	}
	return out
}

type TripListResponse struct {
	List       []TripResponse                 `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToTripList(rows []entity.DeliveryTrip, page, limit int, more bool) TripListResponse {
	out := TripListResponse{List: make([]TripResponse, len(rows)), Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i := range rows {
		out.List[i] = ToTripResponse(&rows[i])
	}
	return out
}

type TripRequest struct {
	DriverID string `json:"driver_id" validate:"required,uuid"`
	Notes    string `json:"notes" validate:"max=300"`
	// OrderNos in the order to visit them.
	OrderNos []string `json:"order_nos" validate:"required,min=1,max=100,dive,max=60"`
}

type TripOrderRequest struct {
	OrderNo string `json:"order_no" validate:"required,max=60"`
}

type ArriveRequest struct {
	ReceiverName string `json:"receiver_name" validate:"required,max=100" example:"Ibu Siti"`
	Note         string `json:"note" validate:"max=300"`
	// PhotoURL comes from /v1/admin/uploads/images.
	PhotoURL string `json:"photo_url" validate:"max=500"`
	// Payment is cash when the driver took the order's total just now; empty
	// when it was paid before or with QRIS.
	Payment string `json:"payment" validate:"omitempty,oneof=cash" enums:"cash"`
}

func (r ArriveRequest) Input() usecase.ArriveInput {
	return usecase.ArriveInput{ReceiverName: r.ReceiverName, Note: r.Note, PhotoURL: r.PhotoURL, Cash: r.Payment == "cash"}
}

type FailStopRequest struct {
	Reason string `json:"reason" validate:"required" enums:"not_home,wrong_address,refused,unreachable,other"`
	// Note is required for other. The shopper reads it.
	Note string `json:"note" validate:"max=250"`
}

type PinRequest struct {
	Latitude  *float64 `json:"latitude" validate:"required,latitude"`
	Longitude *float64 `json:"longitude" validate:"required,longitude"`
}

type PositionRequest struct {
	Latitude  *float64 `json:"latitude" validate:"required,latitude"`
	Longitude *float64 `json:"longitude" validate:"required,longitude"`
	Accuracy  float64  `json:"accuracy" validate:"min=0"`
}

type TripDepositRequest struct {
	// ClientID makes sending it again safe.
	ClientID      string `json:"client_id" validate:"required,max=64"`
	CashAccountID string `json:"cash_account_id" validate:"required,uuid"`
	// Amount is what was really handed over; a difference from cash_held is booked as a cash adjustment.
	Amount string `json:"amount" validate:"required" example:"350000"`
	Note   string `json:"note" validate:"max=300"`
}

func (r TripDepositRequest) Input() (entity.TripDeposit, error) {
	var dec DecimalFields
	return entity.TripDeposit{ClientID: r.ClientID, CashAccountID: r.CashAccountID, Amount: dec.Parse("amount", r.Amount), Note: r.Note}, dec.Err()
}

// DoorPaymentResponse is what the shopper scans on the driver's phone.
type DoorPaymentResponse struct {
	Amount string `json:"amount"`
	// QR is the text to draw: a QRIS code (kind qris), or the address of the
	// gateway's payment page (kind link).
	QR        string    `json:"qr"`
	Kind      string    `json:"kind" enums:"qris,link"`
	ExpiresAt time.Time `json:"expires_at"`
	// SimulatorURL is where this test code is paid; empty in production.
	SimulatorURL string `json:"simulator_url"`
}

func ToDoorPayment(p *usecase.DoorPayment) DoorPaymentResponse {
	out := DoorPaymentResponse{Amount: money.String(p.Amount), QR: p.Code, Kind: "qris", ExpiresAt: p.ExpiresAt,
		SimulatorURL: p.SimulatorURL}
	if p.Code == "" {
		out.QR, out.Kind = p.RedirectURL, "link"
	}
	return out
}

// OrderDriverResponse is who brings an order.
type OrderDriverResponse struct {
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Vehicle string `json:"vehicle" enums:"motorcycle,car,van"`
	PlateNo string `json:"plate_no"`
	// Heading: the driver is on the way to this address now.
	Heading bool `json:"heading"`
}

func toOrderDriver(d *entity.OrderDelivery) *OrderDriverResponse {
	return &OrderDriverResponse{Name: d.Driver.Name, Phone: d.Driver.Phone, Vehicle: d.Driver.Vehicle, PlateNo: d.Driver.PlateNo,
		Heading: d.StopStatus == entity.StopHeading}
}

// OrderDriverStatusResponse has a null driver when nobody brings the order now.
type OrderDriverStatusResponse struct {
	Driver *OrderDriverResponse `json:"driver"`
	// Turn is this order's place in the trip; null once it is finished.
	Turn *OrderTurnResponse `json:"turn"`
	// Stops are the other ones on the map.
	Stops []OrderStopResponse `json:"stops"`
	// Position is shared until this stop is finished.
	Position *DriverPositionResponse `json:"position"`
	// Way goes from there to this address along the roads, past the stops
	// before it; null when it is not known.
	Way *OrderWayResponse `json:"way"`
	// Passed is the way already driven, from the store on.
	Passed [][]float64 `json:"passed"`
	// Store is its [longitude, latitude]; null when it is not known.
	Store []float64 `json:"store"`
}

type OrderTurnResponse struct {
	Number int `json:"number" example:"3"`
	Total  int `json:"total" example:"5"`
	// Before are the stops still to visit first.
	Before int `json:"before"`
}

// OrderStopResponse is another stop of the trip; whose it is stays private.
type OrderStopResponse struct {
	Number int  `json:"number"`
	Done   bool `json:"done"`
	// At is [longitude, latitude].
	At []float64 `json:"at"`
}

type OrderWayResponse struct {
	// Line is [longitude, latitude] of every bend.
	Line [][]float64 `json:"line"`
	// Metres and seconds.
	Distance float64 `json:"distance"`
	Duration float64 `json:"duration"`
}

func ToOrderDriverStatus(d usecase.OrderDriver) OrderDriverStatusResponse {
	out := OrderDriverStatusResponse{Position: toPosition(d.Position), Stops: []OrderStopResponse{}, Passed: lngLats(d.Passed)}
	if d.Store != nil {
		out.Store = []float64{d.Store.Longitude, d.Store.Latitude}
	}
	left := 0
	for i, s := range d.Stops {
		switch {
		case s.Mine:
			out.Turn = &OrderTurnResponse{Number: i + 1, Total: len(d.Stops), Before: left}
		case s.At != nil:
			out.Stops = append(out.Stops, OrderStopResponse{Number: i + 1, Done: s.Done, At: []float64{s.At.Longitude, s.At.Latitude}})
		}
		if !s.Done {
			left++
		}
	}
	if d.Delivery != nil {
		out.Driver = toOrderDriver(d.Delivery)
	}
	if d.Way != nil {
		out.Way = &OrderWayResponse{Line: lngLats(d.Way.Line), Distance: d.Way.Distance, Duration: d.Way.Duration}
	}
	return out
}

// OrderTripResponse is an order's latest place on a driver's trip.
type OrderTripResponse struct {
	ID           string `json:"id"`
	Number       string `json:"number"`
	Status       string `json:"status" enums:"assigned,on_road,done"`
	StopStatus   string `json:"stop_status" enums:"pending,heading,delivered,failed"`
	DriverName   string `json:"driver_name"`
	DriverPhone  string `json:"driver_phone"`
	FailReason   string `json:"fail_reason"`
	Note         string `json:"note"`
	ReceiverName string `json:"receiver_name"`
	PhotoURL     string `json:"photo_url"`
}

func toOrderTrip(d *entity.OrderDelivery) *OrderTripResponse {
	if d == nil {
		return nil
	}
	return &OrderTripResponse{ID: d.TripID, Number: d.TripNumber, Status: string(d.TripStatus), StopStatus: string(d.StopStatus),
		DriverName: d.Driver.Name, DriverPhone: d.Driver.Phone, FailReason: d.FailReason, Note: d.Note,
		ReceiverName: d.ReceiverName, PhotoURL: d.PhotoURL}
}
