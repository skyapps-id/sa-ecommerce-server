package order

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/ports/usecase"
)

// completeBatch is how many orders one worker tick completes.
const completeBatch = 100

// Fulfilment (RFC 0004 §4, M5): the admin moves a paid order through
// processing, shipping and delivery; the shopper or the worker completes it.

func (u *Usecase) AdminList(ctx context.Context, f entity.AdminOrderFilter) (*usecase.AdminOrderList, error) {
	for _, s := range f.Statuses {
		if !entity.ValidOrderStatus(s) {
			return nil, invalid("status", "unknown status")
		}
	}
	if f.CustomerID != "" {
		if _, err := uuid.Parse(f.CustomerID); err != nil {
			return nil, invalid("customer_id", "must be an id")
		}
	}
	if !f.From.IsZero() && !f.To.IsZero() && !f.From.Before(f.To) {
		return nil, invalid("to", "must be after from")
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 20
	}
	f.Query = strings.TrimSpace(f.Query)
	if utf8.RuneCountInString(f.Query) > 100 {
		f.Query = string([]rune(f.Query)[:100])
	}
	list, more, err := u.Orders.ListAdmin(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list orders", err)
	}
	counts, refund, err := u.Orders.CountByStatus(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to count orders", err)
	}
	requests, err := u.Orders.CountCancelRequests(ctx, maxCancelRequests)
	if err != nil {
		return nil, internal(ctx, "failed to count cancel requests", err)
	}
	return &usecase.AdminOrderList{Orders: list, HasMore: more, Counts: counts, NeedsRefund: refund,
		CancelRequests: requests}, nil
}

func (u *Usecase) AdminGet(ctx context.Context, orderNo string) (*entity.Order, error) {
	o, err := u.Orders.FindByNo(ctx, nil, strings.TrimSpace(orderNo))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errOrderNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to load order", err)
	}
	if o.Money, err = u.Money.Of(ctx, nil, o); err != nil {
		return nil, err
	}
	return o, nil
}

func (u *Usecase) Process(ctx context.Context, orderNo, adminID string) (*entity.Order, error) {
	return u.adminMove(ctx, orderNo, adminID, entity.OrderProcessing, "", nil)
}

func (u *Usecase) Ship(ctx context.Context, orderNo, adminID string, in usecase.ShipInput) (*entity.Order, error) {
	tracking, err := cleanTracking(in.TrackingNo)
	if err != nil {
		return nil, err
	}
	return u.adminMove(ctx, orderNo, adminID, entity.OrderShipped, in.Note, func(tx *gorm.DB, o *entity.Order) error {
		tracking := tracking
		if tracking == "" && o.Booking.Waiting() {
			tracking = o.Booking.TrackingNo
		}
		if tracking == "" && o.CourierCode != entity.CourierStore {
			return invalid("tracking_no", "required")
		}
		if err := u.Orders.SaveShipment(ctx, tx, &entity.Shipment{OrderID: o.ID, CourierCode: o.CourierCode,
			CourierName: o.CourierName, ServiceName: o.ServiceName, TrackingNo: tracking}); err != nil {
			return err
		}
		return u.Mail.Order(ctx, tx, entity.EmailOrderShipped, o, "")
	})
}

func (u *Usecase) UpdateTracking(ctx context.Context, orderNo, adminID, trackingNo string) (*entity.Order, error) {
	tracking, err := cleanTracking(trackingNo)
	if err != nil {
		return nil, err
	}
	o, err := u.AdminGet(ctx, orderNo)
	if err != nil {
		return nil, err
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if cur.Status != entity.OrderShipped || cur.Shipment == nil {
			return apperror.New(apperror.OrderInvalidTransition, "the tracking number can only change while the order is shipped")
		}
		if tracking == "" && cur.CourierCode != entity.CourierStore {
			return invalid("tracking_no", "required")
		}
		if tracking == cur.Shipment.TrackingNo {
			return nil
		}
		s := *cur.Shipment
		s.TrackingNo = tracking
		if err := u.Orders.SaveShipment(ctx, tx, &s); err != nil {
			return err
		}
		return u.history(ctx, tx, cur.ID, cur.Status, cur.Status, entity.ActorAdmin, &adminID,
			"tracking number: "+orDash(cur.Shipment.TrackingNo)+" → "+orDash(tracking))
	})
	if err != nil {
		return nil, wrap(ctx, "failed to update tracking number", err)
	}
	return u.AdminGet(ctx, o.OrderNo)
}

func (u *Usecase) Deliver(ctx context.Context, orderNo, adminID string) (*entity.Order, error) {
	return u.adminMove(ctx, orderNo, adminID, entity.OrderDelivered, "", nil)
}

// RefundDone books the money that went back and clears the refund flag.
func (u *Usecase) RefundDone(ctx context.Context, orderNo, adminID string, in entity.OrderRefundInput) (*entity.Order, error) {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 300 {
		return nil, invalid("note", "max 300 characters")
	}
	o, err := u.AdminGet(ctx, orderNo)
	if err != nil {
		return nil, err
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if !cur.NeedsRefund {
			return apperror.New(apperror.OrderInvalidTransition, "this order has no refund pending")
		}
		// At the gateway the money goes back the way it came.
		if in.Via == entity.RefundAccount && cur.RefundState() != entity.RefundReady {
			return errRefundAccountRequired()
		}
		r, err := u.Money.Refund(ctx, tx, adminID, cur, in)
		if err != nil {
			return err
		}
		if err := u.Orders.ClearNeedsRefund(ctx, tx, cur.ID); err != nil {
			return err
		}
		from := "gateway"
		if r.Via == entity.RefundAccount {
			from = r.CashAccount + " → " + describe(cur.RefundAccount)
		}
		msg := "refund done: Rp " + thousands(money.String(r.Amount)) + " (" + from + ")"
		if in.Note != "" {
			msg += ": " + in.Note
		}
		if err := u.history(ctx, tx, cur.ID, cur.Status, cur.Status, entity.ActorAdmin, &adminID, msg); err != nil {
			return err
		}
		return u.Mail.Order(ctx, tx, entity.EmailRefundSent, cur, money.String(r.Amount))
	})
	if err != nil {
		return nil, wrap(ctx, "failed to mark refund", err)
	}
	return u.AdminGet(ctx, o.OrderNo)
}

// Complete is the shopper confirming they received the order.
func (u *Usecase) Complete(ctx context.Context, orderNo string, access usecase.OrderAccess) (*entity.Order, error) {
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	var actorID *string
	if access.CustomerID != "" {
		actorID = &access.CustomerID
	}
	loyalty, err := u.Loyalty.Settings(ctx)
	if err != nil {
		return nil, err
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if !cur.CanMove(entity.OrderCompleted, entity.ActorCustomer) {
			return apperror.New(apperror.OrderInvalidTransition, "this order cannot be marked received")
		}
		if err := u.setStatus(ctx, tx, cur, entity.OrderCompleted); err != nil {
			return err
		}
		if err := u.history(ctx, tx, cur.ID, cur.Status, entity.OrderCompleted, entity.ActorCustomer, actorID, "received"); err != nil {
			return err
		}
		return u.Loyalty.Award(ctx, tx, loyalty, []*entity.Order{cur})
	})
	if err != nil {
		return nil, wrap(ctx, "failed to complete order", err)
	}
	return u.Orders.FindByNo(ctx, nil, o.OrderNo)
}

func (u *Usecase) CompleteDue(ctx context.Context) (int, error) {
	loyalty, err := u.Loyalty.Settings(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for n < completeBatch {
		done := false
		// One order per transaction, as in ExpireDue.
		err := u.inTx(ctx, func(tx *gorm.DB) error {
			done = false
			ids, err := u.Orders.DueForCompletion(ctx, tx, clock.Now().Add(-u.cfg.CompleteAfter), 1)
			if err != nil || len(ids) == 0 {
				return err
			}
			o, err := u.Orders.Lock(ctx, tx, ids[0])
			if err != nil {
				return err
			}
			if err := u.setStatus(ctx, tx, o, entity.OrderCompleted); err != nil {
				return err
			}
			if err := u.history(ctx, tx, o.ID, o.Status, entity.OrderCompleted, entity.ActorSystem, nil,
				"completed automatically"); err != nil {
				return err
			}
			done = true
			return u.Loyalty.Award(ctx, tx, loyalty, []*entity.Order{o})
		})
		if err != nil {
			return n, internal(ctx, "failed to complete orders", err)
		}
		if !done {
			break
		}
		n++
	}
	return n, nil
}

// adminMove takes an order one step along by an admin; before runs in the
// same transaction once the move is allowed (e.g. to save the shipment).
func (u *Usecase) adminMove(ctx context.Context, orderNo, adminID string, to entity.OrderStatus, note string,
	before func(tx *gorm.DB, o *entity.Order) error) (*entity.Order, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 300 {
		return nil, invalid("note", "max 300 characters")
	}
	o, err := u.AdminGet(ctx, orderNo)
	if err != nil {
		return nil, err
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if !cur.CanMove(to, entity.ActorAdmin) {
			return apperror.New(apperror.OrderInvalidTransition, "this order cannot go from "+string(cur.Status)+" to "+string(to))
		}
		if cur.CancelWaiting() {
			return apperror.New(apperror.CancelRequestPending, "answer the shopper's cancel request first")
		}
		if before != nil {
			if err := before(tx, cur); err != nil {
				return err
			}
		}
		if err := u.setStatus(ctx, tx, cur, to); err != nil {
			return err
		}
		return u.history(ctx, tx, cur.ID, cur.Status, to, entity.ActorAdmin, &adminID, note)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to update order", err)
	}
	return u.AdminGet(ctx, o.OrderNo)
}

// setStatus moves a locked order, failing if it changed meanwhile.
func (u *Usecase) setStatus(ctx context.Context, tx *gorm.DB, o *entity.Order, to entity.OrderStatus) error {
	ok, err := u.Orders.SetStatus(ctx, tx, o.ID, o.Status, to, clock.Now())
	if err != nil {
		return err
	}
	if !ok {
		return apperror.New(apperror.OrderInvalidTransition, "order changed meanwhile")
	}
	return nil
}

// cleanTracking trims a tracking number; couriers use letters, digits and dashes.
func cleanTracking(s string) (string, error) {
	s = strings.ToUpper(strings.Join(strings.Fields(s), ""))
	if utf8.RuneCountInString(s) > 50 {
		return "", invalid("tracking_no", "max 50 characters")
	}
	for _, r := range s {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '/' || r == '.') {
			return "", invalid("tracking_no", "letters, digits, - / . only")
		}
	}
	return s, nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// thousands writes whole rupiah the Indonesian way: "143000" becomes "143.000".
func thousands(s string) string {
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}
