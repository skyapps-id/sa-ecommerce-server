package model

import (
	"fmt"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
)

// CheckoutAddressRequest is an address typed at checkout, not saved.
type CheckoutAddressRequest struct {
	RecipientName string `json:"recipient_name" validate:"required,max=100"`
	Phone         string `json:"phone" validate:"required,max=20"`
	AddressLine   string `json:"address_line" validate:"required,max=200"`
	// RegionCode is the village from /v1/regions.
	RegionCode string   `json:"region_code" validate:"required,max=13" example:"31.71.01.1001"`
	PostalCode string   `json:"postal_code" validate:"omitempty,len=5,numeric"`
	Latitude   *float64 `json:"latitude" validate:"omitempty,latitude"`
	Longitude  *float64 `json:"longitude" validate:"omitempty,longitude"`
	Note       string   `json:"note" validate:"max=200"`
}

func (r *CheckoutAddressRequest) entity() *entity.Address {
	if r == nil {
		return nil
	}
	return &entity.Address{RecipientName: r.RecipientName, Phone: r.Phone, AddressLine: r.AddressLine,
		RegionCode: r.RegionCode, PostalCode: r.PostalCode, Latitude: r.Latitude, Longitude: r.Longitude, Note: r.Note}
}

// DestinationRequest is a saved address (signed in) or a typed one; neither
// means pick-up only.
type DestinationRequest struct {
	AddressID string                  `json:"address_id" validate:"omitempty,uuid"`
	Address   *CheckoutAddressRequest `json:"address"`
}

func (r DestinationRequest) Destination() *usecase.Destination {
	if r.AddressID == "" && r.Address == nil {
		return nil
	}
	return &usecase.Destination{AddressID: r.AddressID, Address: r.Address.entity()}
}

// ShipmentChoiceRequest is the delivery picked for what one branch ships.
type ShipmentChoiceRequest struct {
	BranchID    string `json:"branch_id" validate:"required,uuid"`
	CourierCode string `json:"courier_code" validate:"required,max=50"`
	ServiceCode string `json:"service_code" validate:"required,max=50"`
}

func toShipmentChoices(rs []ShipmentChoiceRequest) []usecase.ShipmentChoice {
	out := make([]usecase.ShipmentChoice, len(rs))
	for i, r := range rs {
		out[i] = usecase.ShipmentChoice{BranchID: r.BranchID, CourierCode: r.CourierCode, ServiceCode: r.ServiceCode}
	}
	return out
}

type CheckoutQuoteRequest struct {
	DestinationRequest
	// Shipments are the deliveries picked so far; a group without one gets its first option.
	Shipments []ShipmentChoiceRequest `json:"shipments" validate:"max=20,dive"`
	// VoucherCodes the shopper entered, at most 5; pricing says which apply.
	VoucherCodes []string `json:"voucher_codes" validate:"max=5,dive,max=60" example:"HEMAT50"`
}

func (r CheckoutQuoteRequest) Choices() []usecase.ShipmentChoice {
	return toShipmentChoices(r.Shipments)
}

type ShippingOptionResponse struct {
	CourierCode string `json:"courier_code" example:"kilat"`
	CourierName string `json:"courier_name" example:"Kilat Express (sandbox)"`
	ServiceCode string `json:"service_code" example:"REG"`
	ServiceName string `json:"service_name" example:"Reguler"`
	Price       string `json:"price" example:"18000"`
	// Etd is in days, e.g. "2-3"; free text for the store's own courier.
	Etd string `json:"etd" example:"2-3"`
	// Kind is provider, store (the store's own courier) or pickup.
	Kind string `json:"kind" enums:"provider,store,pickup"`
	// Selected: it is the one priced for its group.
	Selected bool `json:"selected"`
	// Pricing is the whole checkout's price with this delivery, the other
	// groups' as selected, and promotions; absent in settings.
	Pricing *PromotionPricingResponse `json:"pricing,omitempty"`
	// COD: with this delivery the checkout may be paid at the door (payment_method "cod").
	COD bool `json:"cod"`
}

type PickupResponse struct {
	Name         string `json:"name"`
	Address      string `json:"address"`
	Hours        string `json:"hours"`
	Instructions string `json:"instructions"`
}

// OrderBranchResponse is where an order ships from.
type OrderBranchResponse struct {
	ID   string `json:"id"`
	Name string `json:"name" example:"Cabang Bandung"`
	// Place is what shoppers call it: the city.
	Place string `json:"place" example:"Bandung"`
}

// CheckoutLineResponse is one cart line in its group.
type CheckoutLineResponse struct {
	VariantID string `json:"variant_id"`
	Quantity  int    `json:"quantity"`
}

// CheckoutGroupResponse is what one branch ships: one order.
type CheckoutGroupResponse struct {
	Branch     OrderBranchResponse      `json:"branch"`
	Lines      []CheckoutLineResponse   `json:"lines"`
	Subtotal   string                   `json:"subtotal" example:"150000"`
	WeightGram int                      `json:"weight_gram"`
	Options    []ShippingOptionResponse `json:"options"`
	// Pickup is set when collecting at the branch is offered.
	Pickup *PickupResponse `json:"pickup"`
}

type CheckoutQuoteResponse struct {
	Subtotal   string `json:"subtotal" example:"150000"`
	WeightGram int    `json:"weight_gram"`
	// Groups are the orders the cart becomes, one per branch that ships; nearly always one.
	Groups []CheckoutGroupResponse `json:"groups"`
	// Pricing is the price before a delivery is chosen.
	Pricing PromotionPricingResponse `json:"pricing"`
	// Vouchers the shopper could pick, the best usable one first.
	Vouchers []VoucherChoiceResponse `json:"vouchers"`
}

func ToShippingOptions(rates []entity.ShippingRate) []ShippingOptionResponse {
	out := make([]ShippingOptionResponse, len(rates))
	for i, r := range rates {
		kind := "provider"
		switch r.CourierCode {
		case entity.CourierStore:
			kind = "store"
		case entity.CourierPickup:
			kind = "pickup"
		}
		out[i] = ShippingOptionResponse{CourierCode: r.CourierCode, CourierName: r.CourierName,
			ServiceCode: r.ServiceCode, ServiceName: r.ServiceName, Price: money.String(r.Price), Etd: r.Etd, Kind: kind}
	}
	return out
}

func toOrderBranch(b *entity.Branch) OrderBranchResponse {
	return OrderBranchResponse{ID: b.ID, Name: b.Name, Place: b.Place()}
}

func toPickup(p *entity.StorePickup) *PickupResponse {
	if p == nil {
		return nil
	}
	return &PickupResponse{Name: p.Name, Address: p.Address, Hours: p.Hours, Instructions: p.Instructions}
}

func ToCheckoutQuoteResponse(q *usecase.ShippingQuote, loc string) CheckoutQuoteResponse {
	goods := q.Promotions.Price(nil)
	out := CheckoutQuoteResponse{Subtotal: money.String(q.Subtotal), WeightGram: q.WeightGram,
		Groups: make([]CheckoutGroupResponse, len(q.Groups)), Vouchers: toVoucherChoices(q.Promotions, loc),
		Pricing: toPromotionPricing(&goods, q.Subtotal.Sub(goods.Discount), loc)}
	for i := range q.Groups {
		g := &q.Groups[i]
		r := CheckoutGroupResponse{Branch: toOrderBranch(&g.Branch),
			Lines: make([]CheckoutLineResponse, len(g.Lines)), Subtotal: money.String(g.Subtotal), WeightGram: g.WeightGram,
			Options: ToShippingOptions(g.Options), Pickup: toPickup(g.Pickup)}
		for k, l := range g.Lines {
			r.Lines[k] = CheckoutLineResponse{VariantID: l.Variant.ID, Quantity: l.Item.Quantity}
		}
		for k := range g.Options {
			rate := &g.Options[k]
			p, _, total := q.Price(i, rate)
			r.Options[k].Pricing = new(toPromotionPricing(&p, total, loc))
			r.Options[k].COD = q.CODFor(i, rate)
			r.Options[k].Selected = rate == g.Selected
		}
		out.Groups[i] = r
	}
	return out
}

// PlaceOrderRequest's name, email and phone are for guests; an account's order uses the account's own.
type PlaceOrderRequest struct {
	ContactName string `json:"contact_name" validate:"required,max=100"`
	Email       string `json:"email" validate:"required,max=254"`
	Phone       string `json:"phone" validate:"required,max=20"`
	// The destination is the one that was quoted.
	DestinationRequest
	// Shipments has the delivery of every group of the quote; BRANCH_CHANGED when those are others now.
	Shipments []ShipmentChoiceRequest `json:"shipments" validate:"required,min=1,max=20,dive"`
	// ExpectedTotal is the total shown to the shopper; PRICE_CHANGED when it differs.
	ExpectedTotal string `json:"expected_total" validate:"required" example:"168000"`
	Note          string `json:"note" validate:"max=300"`
	// PaymentMethod is one of /v1/checkout/payment-methods; empty leaves the choice for the order page;
	// "cod" pays at the door, for an option that allows it.
	PaymentMethod string `json:"payment_method" validate:"max=50" example:"SANDBOX_QRIS"`
	// VoucherCodes as sent to the quote. One that no longer applies is left out: expected_total guards the price.
	VoucherCodes []string `json:"voucher_codes" validate:"max=5,dive,max=60"`
}

func (r PlaceOrderRequest) Input() (usecase.CheckoutInput, error) {
	var dec DecimalFields
	in := usecase.CheckoutInput{ContactName: r.ContactName, Email: r.Email, Phone: r.Phone,
		Destination: r.Destination(), Shipments: toShipmentChoices(r.Shipments), Note: r.Note, PaymentMethod: r.PaymentMethod,
		VoucherCodes:  r.VoucherCodes,
		ExpectedTotal: dec.Parse("expected_total", r.ExpectedTotal)}
	return in, dec.Err()
}

type OrderAddressResponse struct {
	RecipientName string   `json:"recipient_name"`
	Phone         string   `json:"phone"`
	AddressLine   string   `json:"address_line"`
	Village       string   `json:"village"`
	District      string   `json:"district"`
	City          string   `json:"city"`
	Province      string   `json:"province"`
	PostalCode    string   `json:"postal_code"`
	Latitude      *float64 `json:"latitude"`
	Longitude     *float64 `json:"longitude"`
	Note          string   `json:"note"`
}

type OrderItemResponse struct {
	ProductID    string  `json:"product_id"`
	VariantID    string  `json:"variant_id"`
	ProductName  string  `json:"product_name"`
	ProductSlug  string  `json:"product_slug"`
	VariantLabel string  `json:"variant_label"`
	SKU          string  `json:"sku"`
	ImageURL     *string `json:"image_url"`
	Price        string  `json:"price" example:"75000"`
	Quantity     int     `json:"quantity"`
	LineTotal    string  `json:"line_total" example:"150000"`
	// Review is what the shopper wrote about the item, while reviews are on.
	Review *OrderReviewResponse `json:"review"`
}

type PaymentResponse struct {
	Status string  `json:"status" enums:"pending,paid,failed,expired"`
	Method *string `json:"method"`
	// Amount is the whole bill's, more than the order's total when it pays for several.
	Amount string `json:"amount" example:"168000"`
	// RedirectURL is the payment page, while the attempt is pending; null when
	// the shopper pays with Code.
	RedirectURL *string `json:"redirect_url"`
	// Code is what to pay with, while the attempt is pending: a virtual account
	// number (code_kind va) or the text to draw as a QR (code_kind qris).
	Code      *string    `json:"code" example:"9901123456789012"`
	CodeKind  *string    `json:"code_kind" enums:"va,qris"`
	ExpiresAt time.Time  `json:"expires_at"`
	PaidAt    *time.Time `json:"paid_at"`
	// Transfer is set when it goes to the store's own bank account.
	Transfer *BankTransferResponse `json:"transfer"`
}

// BankTransferResponse is where the shopper sends the money and how far the
// store is with it. The amount to send is the payment's.
type BankTransferResponse struct {
	BankName      string `json:"bank_name" example:"BCA"`
	AccountNumber string `json:"account_number" example:"1234567890"`
	AccountHolder string `json:"account_holder" example:"TOKO SA"`
	// Status: waiting for proof, submitted (the store is checking), rejected (the shopper may send it again) or received.
	Status      string     `json:"status" enums:"waiting,submitted,rejected,received"`
	SenderName  string     `json:"sender_name"`
	SubmittedAt *time.Time `json:"submitted_at"`
	// RejectReason is why the store refused.
	RejectReason string `json:"reject_reason"`
	// ReceivedAmount is what arrived; null until then.
	ReceivedAmount *string `json:"received_amount" example:"149877"`
}

func toBankTransfer(t *entity.BankTransfer) *BankTransferResponse {
	if t == nil {
		return nil
	}
	return &BankTransferResponse{BankName: t.BankName, AccountNumber: t.AccountNumber, AccountHolder: t.AccountHolder,
		Status: t.Status, SenderName: t.SenderName, SubmittedAt: t.SubmittedAt, RejectReason: t.RejectReason,
		ReceivedAmount: money.StringPtr(t.ReceivedAmount)}
}

// OrderBillResponse is a checkout that became several orders.
type OrderBillResponse struct {
	// Total is what one payment pays for all of them; for orders paid at the door, this order's own total.
	Total string `json:"total" example:"318000"`
	// Orders are the others of the checkout.
	Orders []OrderSiblingResponse `json:"orders"`
}

type OrderSiblingResponse struct {
	OrderNo string `json:"order_no" example:"SA-261228-7KQ2N"`
	Status  string `json:"status" enums:"PENDING_PAYMENT,PAID,CONFIRMED,PROCESSING,SHIPPED,DELIVERED,COMPLETED,EXPIRED,CANCELLED"`
	Total   string `json:"total" example:"150000"`
	// Place is the city it ships from.
	Place string `json:"place" example:"Bandung"`
}

type OrderResponse struct {
	OrderNo string `json:"order_no" example:"SA-261228-7KQ2M"`
	// Branch it ships from; null to a shopper while the store has only one.
	Branch *OrderBranchResponse `json:"branch"`
	// Bill is null when the checkout made this order only, and in lists.
	Bill        *OrderBillResponse    `json:"bill"`
	Status      string                `json:"status" enums:"PENDING_PAYMENT,PAID,CONFIRMED,PROCESSING,SHIPPED,DELIVERED,COMPLETED,EXPIRED,CANCELLED"`
	ContactName string                `json:"contact_name"`
	Email       string                `json:"email"`
	Phone       string                `json:"phone"`
	Address     *OrderAddressResponse `json:"address"`
	CourierCode string                `json:"courier_code"`
	CourierName string                `json:"courier_name"`
	ServiceCode string                `json:"service_code"`
	ServiceName string                `json:"service_name"`
	ShippingEtd string                `json:"shipping_etd"`
	// IsPickup: the shopper collects the order at the store.
	IsPickup bool `json:"is_pickup"`
	// IsCOD: paid at the door. CODDue is what is still to be paid there; "0" when nothing is.
	IsCOD  bool   `json:"is_cod"`
	CODDue string `json:"cod_due" example:"168000"`
	// Driver has the parcel with them now (the store's own courier); null otherwise, and in the shopper's list.
	Driver       *OrderDriverResponse `json:"driver"`
	Subtotal     string               `json:"subtotal"`
	ShippingCost string               `json:"shipping_cost"`
	Discount     string               `json:"discount"`
	// UniqueCode is the part of discount that a bank transfer leaves off so the
	// store can find it; "0" for other payments.
	UniqueCode      string     `json:"unique_code" example:"0"`
	Total           string     `json:"total"`
	TotalWeightGram int        `json:"total_weight_gram"`
	Note            string     `json:"note"`
	ExpiresAt       time.Time  `json:"expires_at"`
	PaidAt          *time.Time `json:"paid_at"`
	ProcessingAt    *time.Time `json:"processing_at"`
	ShippedAt       *time.Time `json:"shipped_at"`
	// DeliveredAt is also when a pick-up order was collected.
	DeliveredAt  *time.Time `json:"delivered_at"`
	CompletedAt  *time.Time `json:"completed_at"`
	CancelledAt  *time.Time `json:"cancelled_at"`
	CancelReason string     `json:"cancel_reason"`
	CreatedAt    time.Time  `json:"created_at"`
	// Promotions are already in discount and shipping_cost; empty in lists.
	Promotions []OrderPromotionResponse `json:"promotions"`
	Shipment   *ShipmentResponse        `json:"shipment"`
	Items      []OrderItemResponse      `json:"items"`
	// Payment is the latest attempt, if any.
	Payment *PaymentResponse `json:"payment"`
	// Invoice is null until the order is paid, and in lists.
	Invoice *InvoiceResponse `json:"invoice"`
	// History is every status the order has had, oldest first.
	History []OrderHistoryResponse `json:"history"`
	// Pickup is where to collect a pick-up order (the store's current details); only on the order page.
	Pickup *PickupResponse `json:"pickup"`
	// CancelRequest: the shopper asked to cancel while the order was being packed.
	CancelRequest *CancelRequestResponse `json:"cancel_request"`
	// TransferReview: the shopper sent proof of a bank transfer and the store is checking it.
	TransferReview bool `json:"transfer_review"`
	// Refund is null unless money goes, or went, back to the shopper; lists have none.
	Refund *OrderRefundInfoResponse `json:"refund"`
	// CanReview: the shopper may write or change reviews of the items. Only on
	// the order page and in the shopper's list.
	CanReview bool `json:"can_review"`
}

// WithReviews adds the shopper's reviews, by order item id, and whether more may be written.
func (r OrderResponse) WithReviews(o *entity.Order, reviews map[string]entity.ProductReview, enabled bool) OrderResponse {
	r.CanReview = enabled && o.Status == entity.OrderCompleted
	for i := range o.Items {
		if rv, ok := reviews[o.Items[i].ID]; ok {
			r.Items[i].Review = new(ToOrderReviewResponse(&rv))
		}
	}
	return r
}

type InvoiceResponse struct {
	Number   string    `json:"number" example:"INV-2026-00001"`
	IssuedAt time.Time `json:"issued_at"`
}

type CancelRequestResponse struct {
	Status string `json:"status" enums:"pending,approved,rejected"`
	Reason string `json:"reason"`
	// Answer is why the store refused.
	Answer    string     `json:"answer"`
	CreatedAt time.Time  `json:"created_at"`
	DecidedAt *time.Time `json:"decided_at"`
}

// WithPickup adds where to collect a pick-up order.
func (r OrderResponse) WithPickup(s *entity.ShippingSettings) OrderResponse {
	if r.IsPickup && s != nil {
		r.Pickup = &PickupResponse{Name: s.Pickup.Name, Address: s.Pickup.Address,
			Hours: s.Pickup.Hours, Instructions: s.Pickup.Instructions}
	}
	return r
}

// ShipmentResponse is the courier carrying the order and its tracking number.
type ShipmentResponse struct {
	CourierCode string `json:"courier_code"`
	CourierName string `json:"courier_name"`
	ServiceName string `json:"service_name"`
	// TrackingNo may be empty for the store's own courier.
	TrackingNo string `json:"tracking_no" example:"KLT2612280001"`
	// Events are the parcel's steps so far, newest first; empty in lists.
	// Arrival is the order's DELIVERED.
	Events []ShipmentEventResponse `json:"events"`
}

type ShipmentEventResponse struct {
	Status string `json:"status" enums:"picked_up,in_transit,out_for_delivery,delivery_failed"`
	// Location may be empty.
	Location string    `json:"location" example:"Gudang Bandung"`
	Note     string    `json:"note"`
	At       time.Time `json:"at"`
}

// OrderHistoryResponse is one status change. Who made it and staff notes stay internal.
type OrderHistoryResponse struct {
	Status string    `json:"status" enums:"PENDING_PAYMENT,PAID,CONFIRMED,PROCESSING,SHIPPED,DELIVERED,COMPLETED,EXPIRED,CANCELLED"`
	At     time.Time `json:"at"`
}

func toOrderAddress(a *entity.OrderAddress) *OrderAddressResponse {
	if a == nil {
		return nil
	}
	return &OrderAddressResponse{RecipientName: a.RecipientName, Phone: a.Phone, AddressLine: a.AddressLine,
		Village: a.Village, District: a.District, City: a.City, Province: a.Province, PostalCode: a.PostalCode,
		Latitude: a.Latitude, Longitude: a.Longitude, Note: a.Note}
}

func toOrderBranchOf(b *entity.OrderBranch) *OrderBranchResponse {
	return &OrderBranchResponse{ID: b.ID, Name: b.Name, Place: b.Place()}
}

func ToOrderResponse(o *entity.Order) OrderResponse {
	out := OrderResponse{
		OrderNo: o.OrderNo, Status: string(o.Status), ContactName: o.ContactName, Email: o.Email, Phone: o.Phone,
		CourierCode: o.CourierCode, CourierName: o.CourierName, ServiceCode: o.CourierService,
		ServiceName: o.ServiceName, ShippingEtd: o.ShippingEtd, IsPickup: o.CourierCode == entity.CourierPickup,
		Subtotal: money.String(o.Subtotal), ShippingCost: money.String(o.ShippingCost),
		Discount: money.String(o.Discount), UniqueCode: money.String(o.UniqueCode), Total: money.String(o.Total), TotalWeightGram: o.TotalWeightGram,
		Note: o.Note, ExpiresAt: o.ExpiresAt, PaidAt: o.PaidAt, ProcessingAt: o.ProcessingAt,
		ShippedAt: o.ShippedAt, DeliveredAt: o.DeliveredAt, CompletedAt: o.CompletedAt,
		CancelledAt: o.CancelledAt, CancelReason: o.CancelReason, CreatedAt: o.CreatedAt,
		Promotions: toOrderPromotions(o.Promotions), TransferReview: o.TransferReview,
		Items: make([]OrderItemResponse, len(o.Items)), History: make([]OrderHistoryResponse, 0, len(o.History)),
	}
	if b := o.Branch; b != nil && !b.Only {
		out.Branch = toOrderBranchOf(b)
	}
	if len(o.Siblings) > 0 {
		out.Bill = &OrderBillResponse{Total: money.String(o.BillTotal()), Orders: make([]OrderSiblingResponse, len(o.Siblings))}
		for i, s := range o.Siblings {
			out.Bill.Orders[i] = OrderSiblingResponse{OrderNo: s.OrderNo, Status: string(s.Status), Total: money.String(s.Total), Place: s.Place}
		}
	}
	if sh := o.Shipment; sh != nil {
		out.Shipment = &ShipmentResponse{CourierCode: sh.CourierCode, CourierName: sh.CourierName,
			ServiceName: sh.ServiceName, TrackingNo: sh.TrackingNo,
			Events: make([]ShipmentEventResponse, len(sh.Events))}
		for i, e := range sh.Events {
			out.Shipment.Events[i] = ShipmentEventResponse{Status: e.Status, Location: e.Location, Note: e.Note, At: e.HappenedAt}
		}
	}
	if i := o.Invoice; i != nil {
		out.Invoice = &InvoiceResponse{Number: i.Number, IssuedAt: i.IssuedAt}
	}
	if r := o.CancelRequest; r != nil {
		out.CancelRequest = &CancelRequestResponse{Status: r.Status, Reason: r.Reason, Answer: r.Answer,
			CreatedAt: r.CreatedAt, DecidedAt: r.DecidedAt}
	}
	out.Refund = toRefundInfo(o, false)
	for _, h := range o.History {
		// Notes that do not change the status (refunds, tracking edits) stay internal.
		if h.FromStatus != nil && *h.FromStatus == h.ToStatus {
			continue
		}
		out.History = append(out.History, OrderHistoryResponse{Status: string(h.ToStatus), At: h.CreatedAt})
	}
	out.Address = toOrderAddress(o.Address)
	out.IsCOD, out.CODDue = o.COD, codDue(o)
	if o.WithDriver() {
		out.Driver = toOrderDriver(o.Delivery)
	}
	for i, it := range o.Items {
		out.Items[i] = OrderItemResponse{ProductID: it.ProductID, VariantID: it.VariantID, ProductName: it.ProductName,
			ProductSlug: it.ProductSlug, VariantLabel: it.VariantLabel, SKU: it.SKU, ImageURL: it.ImageURL,
			Price: money.String(it.Price), Quantity: it.Quantity, LineTotal: money.String(it.LineTotal)}
	}
	if p := o.Payment; p != nil {
		pr := &PaymentResponse{Status: p.Status, Method: p.Method, Amount: money.String(p.Amount), ExpiresAt: p.ExpiresAt, PaidAt: p.PaidAt,
			Transfer: toBankTransfer(p.Transfer)}
		if p.Status == entity.PaymentPending && p.RedirectURL != "" {
			url := p.RedirectURL
			pr.RedirectURL = &url
		}
		if p.Status == entity.PaymentPending && p.Code != "" {
			kind, code := p.CodeKind, p.Code
			pr.CodeKind, pr.Code = &kind, &code
		}
		out.Payment = pr
	}
	return out
}

type OrderedItemOption struct {
	Name  string `json:"name" example:"Ukuran"`
	Value string `json:"value" example:"M"`
}

// LiveProductResponse is the ordered product as the store shows it now.
type LiveProductResponse struct {
	Slug string `json:"slug"`
	// Price of the ordered variant now; null when that variant is no longer sold.
	Price   *string `json:"price" example:"80000"`
	InStock bool    `json:"in_stock"`
}

// OrderedItemResponse is the item as it was when the order was placed.
type OrderedItemResponse struct {
	OrderNo   string    `json:"order_no"`
	OrderedAt time.Time `json:"ordered_at"`
	// IsComplete is false for orders from before snapshots were kept, whose
	// product changed since: description, category, options and other images are missing.
	IsComplete     bool                   `json:"is_complete"`
	Name           string                 `json:"name"`
	Category       string                 `json:"category"`
	Description    string                 `json:"description"`
	Images         []ProductImageResponse `json:"images"`
	VariantLabel   string                 `json:"variant_label"`
	Options        []OrderedItemOption    `json:"options"`
	Specs          []SpecResponse         `json:"specs"`
	SKU            string                 `json:"sku"`
	WeightGram     int                    `json:"weight_gram"`
	Price          string                 `json:"price" example:"75000"`
	CompareAtPrice *string                `json:"compare_at_price" example:"99000"`
	Quantity       int                    `json:"quantity"`
	LineTotal      string                 `json:"line_total" example:"150000"`
	// Live is null when the product is no longer sold.
	Live *LiveProductResponse `json:"live"`
}

// ToOrderedItemResponse renders the content in loc, as far as it was translated then.
func ToOrderedItemResponse(in *usecase.OrderedItem, loc string) OrderedItemResponse {
	it := in.Item
	out := OrderedItemResponse{OrderNo: in.Order.OrderNo, OrderedAt: in.Order.CreatedAt, Name: it.ProductName,
		Images: []ProductImageResponse{}, VariantLabel: it.VariantLabel, Options: []OrderedItemOption{}, Specs: []SpecResponse{}, SKU: it.SKU,
		WeightGram: it.WeightGram, Price: money.String(it.Price), Quantity: it.Quantity, LineTotal: money.String(it.LineTotal)}
	if s := in.Snapshot; s != nil {
		p := s.Product.Localized(loc)
		out.IsComplete = true
		out.Name, out.Description, out.Category = p.Name, p.Description, p.Category.Name
		out.Images = toImages(p.Images)
		out.Specs = toSpecs(p.Specs)
		out.CompareAtPrice = money.StringPtr(s.CompareAtPrice)
		for _, name := range p.OptionNames {
			if v := p.Variants[0].Options[name]; v != "" {
				out.Options = append(out.Options, OrderedItemOption{Name: name, Value: v})
			}
		}
	} else if it.ImageURL != nil {
		out.Images = append(out.Images, ProductImageResponse{URL: *it.ImageURL})
	}
	if in.Live != nil {
		live := &LiveProductResponse{Slug: in.Live.Localized(loc).Slug}
		for _, v := range in.Live.Variants {
			if v.ID == it.VariantID {
				live.Price, live.InStock = new(money.String(v.SellingPrice())), v.Available() > 0
			}
		}
		out.Live = live
	}
	return out
}

type PlaceOrderResponse struct {
	// Order is the one to show next.
	Order OrderResponse `json:"order"`
	// OrderNos are all the orders the checkout became.
	OrderNos []string `json:"order_nos"`
	// AccessToken opens each of them without signing in: keep it (X-Order-Token).
	AccessToken string `json:"access_token"`
	// RedirectURL is the payment page; empty when the order page has the code to
	// pay with, or still has to ask for a method.
	RedirectURL string `json:"redirect_url"`
}

func ToPlaceOrderResponse(p *usecase.PlacedOrder) PlaceOrderResponse {
	out := PlaceOrderResponse{Order: ToOrderResponse(p.Order), OrderNos: make([]string, len(p.Orders)),
		AccessToken: p.AccessToken, RedirectURL: p.RedirectURL}
	for i, o := range p.Orders {
		out.OrderNos[i] = o.OrderNo
	}
	return out
}

type CancelOrderRequest struct {
	// Reason is required once the order is paid.
	Reason string `json:"reason" validate:"max=300" example:"Ingin mengubah alamat"`
	// RefundAccount is required once the order is paid.
	RefundAccount *RefundAccountRequest `json:"refund_account"`
}

func (r CancelOrderRequest) ToInput() usecase.CancelInput {
	in := usecase.CancelInput{Reason: r.Reason}
	if r.RefundAccount != nil {
		in.RefundAccount = new(r.RefundAccount.ToInput())
	}
	return in
}

type PayOrderRequest struct {
	// PaymentMethod is one of /v1/checkout/payment-methods; empty keeps the current one.
	PaymentMethod string `json:"payment_method" validate:"max=50" example:"SANDBOX_VA_BCA"`
}

type PayOrderResponse struct {
	// RedirectURL is empty when the order now has a code to pay with.
	RedirectURL string `json:"redirect_url"`
}

type PaymentMethodResponse struct {
	Code string `json:"code" example:"SANDBOX_VA_BCA"`
	// Kind: va and qris are paid with a code the store shows, transfer to the store's own bank account, the others on the gateway's page.
	Kind string `json:"kind" enums:"va,qris,ewallet,card,store,transfer,online"`
	Name string `json:"name" example:"BCA Virtual Account"`
	// MinAmount is the smallest total it can pay; "0" for no limit.
	MinAmount string `json:"min_amount" example:"10000"`
}

type PaymentOptionsResponse struct {
	// Methods is empty when the shopper picks one on the gateway's own page.
	Methods []PaymentMethodResponse `json:"methods"`
	// SimulatorURL is where test codes are paid; empty in production.
	SimulatorURL string `json:"simulator_url"`
}

func ToPaymentOptionsResponse(o payment.Options) PaymentOptionsResponse {
	out := PaymentOptionsResponse{Methods: make([]PaymentMethodResponse, len(o.Methods)), SimulatorURL: o.SimulatorURL}
	for i, m := range o.Methods {
		out.Methods[i] = PaymentMethodResponse{Code: m.Code, Kind: m.Kind, Name: m.Name, MinAmount: money.String(m.MinAmount)}
	}
	return out
}

type OrderListResponse struct {
	List       []OrderResponse                `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
	// Counts has every tab (to_pay, to_ship, to_receive, completed, cancelled), whatever tab is asked for; a search narrows them too.
	Counts map[string]int `json:"counts"`
}

func ToOrderListResponse(orders []entity.Order, page, limit int, hasMore bool, counts map[entity.OrderTab]int) OrderListResponse {
	out := OrderListResponse{List: make([]OrderResponse, len(orders)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, hasMore), Counts: map[string]int{}}
	for t, n := range counts {
		out.Counts[string(t)] = n
	}
	for i := range orders {
		out.List[i] = ToOrderResponse(&orders[i])
	}
	return out
}

// Admin orders

type AdminOrderHistoryResponse struct {
	FromStatus *string `json:"from_status"`
	ToStatus   string  `json:"to_status"`
	// Actor is system, customer, admin or driver.
	Actor     string    `json:"actor" enums:"system,customer,admin,driver"`
	ActorID   *string   `json:"actor_id"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

// AdminOrderResponse is the order with what only staff see.
type AdminOrderResponse struct {
	OrderResponse
	CustomerID *string `json:"customer_id"`
	// NeedsRefund: money was received that must go back.
	NeedsRefund  bool                        `json:"needs_refund"`
	AdminHistory []AdminOrderHistoryResponse `json:"admin_history"`
	// NextActions are what the admin may do now: process, ship, deliver, cancel, refund_done, edit_tracking, track, assign_driver;
	// or approve_cancel and reject_cancel while the shopper waits for an answer.
	// receive_transfer and reject_transfer answer a bank transfer; the list leaves them out.
	// Only in the detail: book_courier, cancel_courier, refresh_courier.
	NextActions []string `json:"next_actions"`
	// Money is null in the list.
	Money *OrderMoneyResponse `json:"money"`
	// Trip is its latest place on a driver's trip.
	Trip *OrderTripResponse `json:"trip"`
	// Courier is the latest one booked through the shipping provider; null in
	// the list and when none was.
	Courier *CourierBookingResponse `json:"courier"`
	// CourierSimulatorURL is where a test parcel on its way is reported
	// delivered; empty in the list and in production.
	CourierSimulatorURL string `json:"courier_simulator_url"`
}

// CourierBookingResponse is a courier asked to collect the order (RFC 0022 §4).
type CourierBookingResponse struct {
	Provider string `json:"provider" example:"biteship"`
	// Status requested means the provider did not answer: book again to find out.
	Status string `json:"status" enums:"requested,booked,picked_up,delivered,returned,cancelled,failed"`
	// Reference is the store's number for it at the provider.
	Reference string `json:"reference" example:"SA-261230-HJSQQ-S1"`
	// TrackingNo is empty until the courier gives one.
	TrackingNo string `json:"tracking_no"`
	// Price is what the provider charges the store.
	Price    string     `json:"price" example:"15000"`
	PickupAt *time.Time `json:"pickup_at"`
	TrackURL string     `json:"track_url"`
	// Error is why it failed, was cancelled or came back.
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toCourierBooking(b *entity.ShipmentBooking) *CourierBookingResponse {
	if b == nil {
		return nil
	}
	return &CourierBookingResponse{Provider: b.Provider, Status: b.Status, Reference: b.Reference, TrackingNo: b.TrackingNo,
		Price: money.String(b.Price), PickupAt: b.PickupAt, TrackURL: b.TrackURL, Error: b.Error,
		CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt}
}

type CancelCourierRequest struct {
	Reason string `json:"reason" validate:"required,max=300" example:"Paket belum siap"`
}

// Admin order actions.
const (
	ActionProcess      = "process"
	ActionShip         = "ship"
	ActionDeliver      = "deliver"
	ActionCancel       = "cancel"
	ActionRefundDone   = "refund_done"
	ActionEditTracking = "edit_tracking"
	ActionTrack        = "track"
	// ActionAssignDriver puts it on a driver's trip.
	ActionAssignDriver = "assign_driver"

	ActionBookCourier    = "book_courier"
	ActionCancelCourier  = "cancel_courier"
	ActionRefreshCourier = "refresh_courier"

	ActionApproveCancel = "approve_cancel"
	ActionRejectCancel  = "reject_cancel"

	ActionReceiveTransfer = "receive_transfer"
	ActionRejectTransfer  = "reject_transfer"
)

func nextActions(o *entity.Order) []string {
	if o.CancelWaiting() {
		return []string{ActionApproveCancel, ActionRejectCancel}
	}
	out := []string{}
	if o.TransferReceivable() {
		out = append(out, ActionReceiveTransfer)
	}
	if o.Payment.UnderReview() {
		return append(out, ActionRejectTransfer)
	}
	if o.CanMove(entity.OrderProcessing, entity.ActorAdmin) {
		out = append(out, ActionProcess)
	}
	if o.CanMove(entity.OrderShipped, entity.ActorAdmin) {
		out = append(out, ActionShip)
	}
	if o.CanMove(entity.OrderDelivered, entity.ActorAdmin) {
		out = append(out, ActionDeliver)
	}
	if o.CanMove(entity.OrderCancelled, entity.ActorAdmin) {
		out = append(out, ActionCancel)
	}
	if o.NeedsRefund {
		out = append(out, ActionRefundDone)
	}
	if o.Status == entity.OrderShipped && o.Shipment != nil {
		out = append(out, ActionEditTracking)
	}
	if o.TrackedByStore() {
		out = append(out, ActionTrack)
	}
	if o.Deliverable() {
		out = append(out, ActionAssignDriver)
	}
	return out
}

func ToAdminOrderResponse(o *entity.Order) AdminOrderResponse {
	out := AdminOrderResponse{OrderResponse: ToOrderResponse(o), CustomerID: o.CustomerID,
		NeedsRefund: o.NeedsRefund, AdminHistory: make([]AdminOrderHistoryResponse, len(o.History)),
		NextActions: nextActions(o), Money: toOrderMoney(o.Money), Courier: toCourierBooking(o.Booking), Trip: toOrderTrip(o.Delivery)}
	out.Refund = toRefundInfo(o, true)
	if o.Branch != nil {
		out.Branch = toOrderBranchOf(o.Branch)
	}
	for i, h := range o.History {
		var from *string
		if h.FromStatus != nil {
			f := string(*h.FromStatus)
			from = &f
		}
		out.AdminHistory[i] = AdminOrderHistoryResponse{FromStatus: from, ToStatus: string(h.ToStatus),
			Actor: h.Actor, ActorID: h.ActorID, Note: h.Note, CreatedAt: h.CreatedAt}
	}
	return out
}

type AdminOrderListResponse struct {
	List       []AdminOrderResponse           `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
	// Counts has every status, whatever the filter.
	Counts map[string]int `json:"counts"`
	// NeedsRefund counts orders waiting for a refund.
	NeedsRefund int `json:"needs_refund"`
	// CancelRequests waiting for an answer; 100 means 100 or more.
	CancelRequests int `json:"cancel_requests"`
	// TransferReviews are bank transfers to check; 100 means 100 or more.
	TransferReviews int `json:"transfer_reviews"`
}

func ToAdminOrderListResponse(r *usecase.AdminOrderList, page, limit int) AdminOrderListResponse {
	out := AdminOrderListResponse{List: make([]AdminOrderResponse, len(r.Orders)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore),
		Counts:     map[string]int{}, NeedsRefund: r.NeedsRefund, CancelRequests: r.CancelRequests, TransferReviews: r.TransferReviews}
	for s, n := range r.Counts {
		out.Counts[string(s)] = n
	}
	for i := range r.Orders {
		out.List[i] = ToAdminOrderResponse(&r.Orders[i])
	}
	return out
}

type ShipOrderRequest struct {
	// TrackingNo is required unless the store's own courier delivers.
	TrackingNo string `json:"tracking_no" validate:"max=60" example:"KLT2612280001"`
	Note       string `json:"note" validate:"max=300"`
}

type UpdateTrackingRequest struct {
	TrackingNo string `json:"tracking_no" validate:"max=60"`
}

type TrackShipmentRequest struct {
	Status string `json:"status" validate:"required,oneof=picked_up in_transit out_for_delivery delivery_failed" enums:"picked_up,in_transit,out_for_delivery,delivery_failed"`
	// Location and Note are shown to the shopper.
	Location string `json:"location" validate:"max=120" example:"Gudang Bandung"`
	Note     string `json:"note" validate:"max=300"`
}

type AdminCancelOrderRequest struct {
	Reason string `json:"reason" validate:"required,max=300" example:"Stok rusak"`
	// Restock puts a paid order's items back on hand.
	Restock bool `json:"restock"`
}

type ApproveCancelRequest struct {
	// Restock puts the items back on hand.
	Restock bool `json:"restock"`
}

type RejectCancelRequest struct {
	Reason string `json:"reason" validate:"required,max=300" example:"Paket sudah diserahkan ke kurir"`
}

type RefundDoneRequest struct {
	// Via: account sends it from cash_account_id; gateway was refunded at the
	// gateway and comes off a later payout.
	Via string `json:"via" validate:"required,oneof=account gateway" enums:"account,gateway"`
	// Amount defaults to money.suggested.
	Amount        *string `json:"amount" example:"150000"`
	CashAccountID string  `json:"cash_account_id" validate:"omitempty,uuid"`
	Note          string  `json:"note" validate:"max=300" example:"Transfer BCA 28/12"`
}

func (r RefundDoneRequest) ToEntity() (entity.OrderRefundInput, error) {
	var dec DecimalFields
	in := entity.OrderRefundInput{Via: entity.RefundVia(r.Via), Amount: dec.Optional("amount", r.Amount),
		CashAccountID: r.CashAccountID, Note: r.Note}
	return in, dec.Err()
}

type OrderRefundResponse struct {
	Via         string `json:"via" enums:"account,gateway"`
	Amount      string `json:"amount"`
	CashAccount string `json:"cash_account"`
	RefundDate  string `json:"refund_date"`
	Note        string `json:"note"`
}

// OrderMoneyResponse is what the order received and gave back (RFC 0012 §6).
type OrderMoneyResponse struct {
	Paid     string `json:"paid"`
	Refunded string `json:"refunded"`
	// Suggested is what should still go back to the shopper.
	Suggested string `json:"suggested"`
	// GatewayRefund: refunding at the gateway is possible.
	GatewayRefund bool                  `json:"gateway_refund"`
	Refunds       []OrderRefundResponse `json:"refunds"`
}

func toOrderMoney(m *entity.OrderMoney) *OrderMoneyResponse {
	if m == nil {
		return nil
	}
	out := &OrderMoneyResponse{Paid: money.String(m.Paid), Refunded: money.String(m.Refunded),
		Suggested: money.String(m.Suggested), GatewayRefund: m.GatewayRefund,
		Refunds: make([]OrderRefundResponse, len(m.Refunds))}
	for i, r := range m.Refunds {
		out.Refunds[i] = OrderRefundResponse{Via: string(r.Via), Amount: money.String(r.Amount),
			CashAccount: r.CashAccount, RefundDate: r.RefundDate.Format(dateLayout), Note: r.Note}
	}
	return out
}

// Admin shipping settings

type ShippingOriginRequest struct {
	ContactName string   `json:"contact_name" validate:"max=100"`
	Phone       string   `json:"phone" validate:"max=20"`
	AddressLine string   `json:"address_line" validate:"max=200"`
	RegionCode  string   `json:"region_code" validate:"max=13" example:"32.73.01.1001"`
	PostalCode  string   `json:"postal_code" validate:"omitempty,len=5,numeric"`
	Latitude    *float64 `json:"latitude" validate:"omitempty,latitude"`
	Longitude   *float64 `json:"longitude" validate:"omitempty,longitude"`
}

type StoreCourierZoneRequest struct {
	// RegionCode is a province, city, district or village code.
	RegionCode string `json:"region_code" validate:"required,max=13" example:"32.73"`
	Price      string `json:"price" validate:"required" example:"10000"`
	Etd        string `json:"etd" validate:"max=20" example:"Hari ini"`
}

type StoreCourierRequest struct {
	Enabled       bool                      `json:"enabled"`
	Name          string                    `json:"name" validate:"max=60"`
	MaxWeightGram int                       `json:"max_weight_gram" validate:"min=0"`
	Zones         []StoreCourierZoneRequest `json:"zones" validate:"max=200,dive"`
	COD           CODSettingsRequest        `json:"cod"`
}

type CODSettingsRequest struct {
	Enabled bool `json:"enabled"`
	// MaxTotal caps an order's total; empty or "0" means no cap.
	MaxTotal     string `json:"max_total" example:"1000000"`
	GuestAllowed bool   `json:"guest_allowed"`
}

type CODSettingsResponse struct {
	Enabled      bool   `json:"enabled"`
	MaxTotal     string `json:"max_total"`
	GuestAllowed bool   `json:"guest_allowed"`
}

type StorePickupRequest struct {
	Enabled      bool   `json:"enabled"`
	Name         string `json:"name" validate:"max=60"`
	Address      string `json:"address" validate:"max=300"`
	Hours        string `json:"hours" validate:"max=100"`
	Instructions string `json:"instructions" validate:"max=300"`
}

type ShippingSettingsRequest struct {
	Origin       ShippingOriginRequest `json:"origin"`
	StoreCourier StoreCourierRequest   `json:"store_courier"`
	Pickup       StorePickupRequest    `json:"pickup"`
}

type CourierSettingsRequest struct {
	// EnabledCouriers are "provider:code" to offer; a provider with none offers all of its couriers.
	EnabledCouriers []string `json:"enabled_couriers" validate:"max=200"`
}

func (r ShippingSettingsRequest) Entity() (entity.ShippingSettings, error) {
	var dec DecimalFields
	s := entity.ShippingSettings{
		Origin: entity.ShippingOrigin{ContactName: r.Origin.ContactName, Phone: r.Origin.Phone,
			AddressLine: r.Origin.AddressLine, RegionCode: r.Origin.RegionCode, PostalCode: r.Origin.PostalCode,
			Latitude: r.Origin.Latitude, Longitude: r.Origin.Longitude},
		StoreCourier: entity.StoreCourier{Enabled: r.StoreCourier.Enabled, Name: r.StoreCourier.Name,
			MaxWeightGram: r.StoreCourier.MaxWeightGram},
		Pickup: entity.StorePickup{Enabled: r.Pickup.Enabled, Name: r.Pickup.Name, Address: r.Pickup.Address,
			Hours: r.Pickup.Hours, Instructions: r.Pickup.Instructions},
	}
	cod := r.StoreCourier.COD
	if cod.MaxTotal == "" {
		cod.MaxTotal = "0"
	}
	s.StoreCourier.COD = entity.CODSettings{Enabled: cod.Enabled, GuestAllowed: cod.GuestAllowed,
		MaxTotal: dec.Parse("store_courier.cod.max_total", cod.MaxTotal)}
	for i, z := range r.StoreCourier.Zones {
		price := dec.Parse(fmt.Sprintf("store_courier.zones[%d].price", i), z.Price)
		s.StoreCourier.Zones = append(s.StoreCourier.Zones,
			entity.StoreCourierZone{RegionCode: z.RegionCode, Price: price, Etd: z.Etd})
	}
	return s, dec.Err()
}

type ShippingOriginResponse struct {
	ContactName string   `json:"contact_name"`
	Phone       string   `json:"phone"`
	AddressLine string   `json:"address_line"`
	RegionCode  string   `json:"region_code"`
	Village     string   `json:"village"`
	District    string   `json:"district"`
	City        string   `json:"city"`
	Province    string   `json:"province"`
	PostalCode  string   `json:"postal_code"`
	Latitude    *float64 `json:"latitude"`
	Longitude   *float64 `json:"longitude"`
}

type StoreCourierZoneResponse struct {
	RegionCode string `json:"region_code"`
	// Name is the area's name, filled by the server.
	Name  string `json:"name"`
	Price string `json:"price"`
	Etd   string `json:"etd"`
}

type StoreCourierResponse struct {
	Enabled       bool                       `json:"enabled"`
	Name          string                     `json:"name"`
	MaxWeightGram int                        `json:"max_weight_gram"`
	Zones         []StoreCourierZoneResponse `json:"zones"`
	COD           CODSettingsResponse        `json:"cod"`
}

type StorePickupResponse struct {
	Enabled      bool   `json:"enabled"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	Hours        string `json:"hours"`
	Instructions string `json:"instructions"`
}

type CourierResponse struct {
	// Provider and Code together, "provider:code", are what enabled_couriers holds.
	Provider string `json:"provider" example:"biteship"`
	Code     string `json:"code"`
	Name     string `json:"name"`
}

type ShippingSettingsResponse struct {
	Origin       ShippingOriginResponse `json:"origin"`
	StoreCourier StoreCourierResponse   `json:"store_courier"`
	Pickup       StorePickupResponse    `json:"pickup"`
}

type CourierSettingsResponse struct {
	EnabledCouriers []string `json:"enabled_couriers"`
	// Couriers are those of the providers in use.
	Couriers []CourierResponse `json:"couriers"`
}

func ToCourierSettingsResponse(enabled []string, couriers []entity.Courier) CourierSettingsResponse {
	out := CourierSettingsResponse{EnabledCouriers: append([]string{}, enabled...), Couriers: make([]CourierResponse, len(couriers))}
	for i, c := range couriers {
		out.Couriers[i] = CourierResponse{Provider: c.Provider, Code: c.Code, Name: c.Name}
	}
	return out
}

func ToShippingSettingsResponse(s *entity.ShippingSettings) ShippingSettingsResponse {
	o := s.Origin
	out := ShippingSettingsResponse{
		Origin: ShippingOriginResponse{ContactName: o.ContactName, Phone: o.Phone, AddressLine: o.AddressLine,
			RegionCode: o.RegionCode, Village: o.Village, District: o.District, City: o.City, Province: o.Province,
			PostalCode: o.PostalCode, Latitude: o.Latitude, Longitude: o.Longitude},
		StoreCourier: StoreCourierResponse{Enabled: s.StoreCourier.Enabled, Name: s.StoreCourier.Name,
			MaxWeightGram: s.StoreCourier.MaxWeightGram, Zones: make([]StoreCourierZoneResponse, len(s.StoreCourier.Zones))},
		Pickup: StorePickupResponse{Enabled: s.Pickup.Enabled, Name: s.Pickup.Name, Address: s.Pickup.Address,
			Hours: s.Pickup.Hours, Instructions: s.Pickup.Instructions},
	}
	cod := s.StoreCourier.COD
	out.StoreCourier.COD = CODSettingsResponse{Enabled: cod.Enabled, MaxTotal: money.String(cod.MaxTotal), GuestAllowed: cod.GuestAllowed}
	for i, z := range s.StoreCourier.Zones {
		out.StoreCourier.Zones[i] = StoreCourierZoneResponse{RegionCode: z.RegionCode, Name: z.Name,
			Price: money.String(z.Price), Etd: z.Etd}
	}
	return out
}
