package order

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
)

// What a driver's trip does to its orders (RFC 0023). The trip holds the
// transaction and locks the orders through LockForTrip.

var _ usecase.DoorOrders = (*Usecase)(nil)

// doorPaymentTTL is how long a code shown at the door can be paid.
const doorPaymentTTL = 30 * time.Minute

func (u *Usecase) LockForTrip(ctx context.Context, tx *gorm.DB, id string) (*entity.Order, error) {
	return u.Orders.Lock(ctx, tx, id)
}

// SetOut hands a locked order to the driver. One brought back before is on
// its way already.
func (u *Usecase) SetOut(ctx context.Context, tx *gorm.DB, o *entity.Order, adminID, note string) error {
	if o.CancelWaiting() {
		return apperror.New(apperror.CancelRequestPending, "answer the shopper's cancel request first").
			WithDetails(map[string]string{"order_no": o.OrderNo})
	}
	if o.Status != entity.OrderShipped {
		if !o.CanMove(entity.OrderShipped, entity.ActorDriver) {
			return apperror.New(apperror.OrderNotDeliverable, "this order cannot leave the store").
				WithDetails(map[string]string{"order_no": o.OrderNo})
		}
		if err := u.setStatus(ctx, tx, o, entity.OrderShipped); err != nil {
			return err
		}
		if err := u.history(ctx, tx, o.ID, o.Status, entity.OrderShipped, entity.ActorDriver, &adminID, note); err != nil {
			return err
		}
		o.Shipment = &entity.Shipment{OrderID: o.ID, CourierCode: o.CourierCode, CourierName: o.CourierName, ServiceName: o.ServiceName}
		if err := u.Orders.SaveShipment(ctx, tx, o.Shipment); err != nil {
			return err
		}
		if err := u.Mail.Order(ctx, tx, entity.EmailOrderShipped, o, ""); err != nil {
			return err
		}
	}
	return u.DoorStep(ctx, tx, o, adminID, entity.ShipmentPickedUp, "")
}

// DoorStep tells the shopper where the parcel is.
func (u *Usecase) DoorStep(ctx context.Context, tx *gorm.DB, o *entity.Order, adminID, step, note string) error {
	tracking := ""
	if o.Shipment != nil {
		tracking = o.Shipment.TrackingNo
	}
	return u.Orders.AddShipmentEvent(ctx, tx, &entity.ShipmentEvent{OrderID: o.ID, TrackingNo: tracking, Status: step,
		Note: clip(note, maxStepNote), Source: entity.ShipmentFromAdmin, AdminID: &adminID, HappenedAt: clock.Now()})
}

// Arrive hands a locked order over at the door. cash means the driver took its
// total in cash just now.
func (u *Usecase) Arrive(ctx context.Context, tx *gorm.DB, o *entity.Order, adminID, note string, cash bool) error {
	if o.Owes() && !cash {
		return apperror.New(apperror.CODUnpaid, "this order has not been paid yet")
	}
	if cash && !o.Owes() {
		return apperror.New(apperror.CODPaid, "this order is already paid: take no cash")
	}
	if !o.CanMove(entity.OrderDelivered, entity.ActorDriver) {
		return apperror.New(apperror.OrderInvalidTransition, "this order is not on its way")
	}
	if err := u.setStatus(ctx, tx, o, entity.OrderDelivered); err != nil {
		return err
	}
	if err := u.history(ctx, tx, o.ID, o.Status, entity.OrderDelivered, entity.ActorDriver, &adminID, note); err != nil {
		return err
	}
	if !o.Owes() {
		return nil
	}
	now := clock.Now()
	if err := u.Payments.ExpirePending(ctx, tx, o.ID, now); err != nil {
		return err
	}
	n, err := u.Payments.CountForCheckout(ctx, tx, o.CheckoutID)
	if err != nil {
		return err
	}
	method := entity.PaymentCash
	p := &entity.Payment{CheckoutID: o.CheckoutID, Parts: []entity.PaymentPart{{OrderID: o.ID, Amount: o.Total}}, Provider: entity.PaymentCOD, InvoiceNo: fmt.Sprintf("%s-P%d", o.OrderNo, n+1),
		Method: &method, Amount: o.Total, Status: entity.PaymentPaid, ExpiresAt: now, PaidAt: &now}
	if err := u.Payments.Create(ctx, tx, p); err != nil {
		return err
	}
	o.Status = entity.OrderDelivered
	if err := u.paidAtDoor(ctx, tx, o, "paid in cash: "+p.InvoiceNo, &adminID); err != nil {
		return err
	}
	// Last, as for every payment.
	if err := u.Money.Received(ctx, tx, o, p); err != nil {
		return err
	}
	return u.invoice(ctx, tx, o, now)
}

// paidAtDoor records that a COD order's money is in; its status stays.
func (u *Usecase) paidAtDoor(ctx context.Context, tx *gorm.DB, o *entity.Order, note string, driverID *string) error {
	at := clock.Now()
	if err := u.Orders.MarkPaid(ctx, tx, o.ID, at); err != nil {
		return err
	}
	o.PaidAt = &at
	actor := entity.ActorSystem
	if driverID != nil {
		actor = entity.ActorDriver
	}
	if err := u.history(ctx, tx, o.ID, o.Status, o.Status, actor, driverID, note); err != nil {
		return err
	}
	return u.Mail.Order(ctx, tx, entity.EmailOrderPaid, o, "")
}

// DoorQRIS opens a QRIS payment for a COD order, or returns the open one.
func (u *Usecase) DoorQRIS(ctx context.Context, orderNo string) (*usecase.DoorPayment, error) {
	o, err := u.AdminGet(ctx, orderNo)
	if err != nil {
		return nil, err
	}
	if !o.Owes() || !o.AwaitsPayment() {
		return nil, apperror.New(apperror.OrderInvalidTransition, "this order is not waiting for payment")
	}
	method, ok := u.doorMethod()
	if !ok {
		return nil, errNoPayment()
	}
	now := clock.Now()
	// A minute left is too short to pay in.
	if p := o.Payment; p != nil && p.Status == entity.PaymentPending && now.Add(time.Minute).Before(p.ExpiresAt) &&
		(method == "" || p.Method != nil && *p.Method == method) && (p.Code != "" || p.RedirectURL != "") {
		return u.doorPayment(p), nil
	}
	p, err := u.startPayment(ctx, []*entity.Order{o}, method, "id", now.Add(doorPaymentTTL))
	if err != nil {
		return nil, err
	}
	return u.doorPayment(p), nil
}

// doorPayment adds where a test code is paid, when its gateway has such a page.
func (u *Usecase) doorPayment(p *entity.Payment) *usecase.DoorPayment {
	out := &usecase.DoorPayment{Payment: p}
	if p.Code == "" || p.Method == nil {
		return out
	}
	if g, err := u.Gateways.For(*p.Method); err == nil && g.Name() == p.Provider {
		if page := g.Options().SimulatorURL; page != "" {
			out.SimulatorURL = page + "?code=" + url.QueryEscape(p.Code)
		}
	}
	return out
}

// DoorPayable: a shopper at the door can pay without cash.
func (u *Usecase) DoorPayable() bool {
	_, ok := u.doorMethod()
	return ok
}

// doorMethod is the store's QRIS; "" is a gateway that asks on its own page.
func (u *Usecase) doorMethod() (string, bool) {
	methods := u.Gateways.Options().Methods
	for _, m := range methods {
		if m.Kind == payment.KindQRIS {
			return m.Code, true
		}
	}
	if len(methods) > 0 {
		return "", false
	}
	_, err := u.Gateways.For("")
	return "", err == nil
}
