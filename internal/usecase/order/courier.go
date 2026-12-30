package order

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/usecase"
)

// deliveredByCourier is the history note of a delivery the courier reported.
const deliveredByCourier = "delivered by courier"

const (
	maxStepLocation = 120
	maxStepNote     = 300
)

func (u *Usecase) HandleShippingNotification(ctx context.Context, provider string, n shipping.Notification) error {
	carrier, ok := u.Carriers.Named(provider)
	if !ok {
		return apperror.New(apperror.NotFound, "unknown shipping provider")
	}
	events, err := carrier.ParseNotification(ctx, n)
	if errors.Is(err, shipping.ErrInvalidSignature) {
		logger.WarnCtx(ctx, "shipping notification with a bad signature", "provider", provider)
		return apperror.New(apperror.ShippingSignatureInvalid, "invalid signature")
	}
	if err != nil {
		logger.WarnCtx(ctx, "unreadable shipping notification", "provider", provider, "error", err)
		return apperror.New(apperror.InvalidRequest, "unreadable notification")
	}
	// One bad parcel must not hold up the others.
	var failed error
	for i := range events {
		if err := u.courierEvent(ctx, provider, &events[i]); err != nil && failed == nil {
			failed = err
		}
	}
	return failed
}

// courierEvent applies one report to the parcel booked through the provider,
// or else to one shipped by hand under that number.
func (u *Usecase) courierEvent(ctx context.Context, provider string, ev *shipping.Event) error {
	if ev.Status == shipping.StatusOther {
		return nil
	}
	// As typed; stored numbers went through the same cleaning.
	if t, err := cleanTracking(ev.TrackingNo); err == nil {
		ev.TrackingNo = t
	} else {
		logger.WarnCtx(ctx, "courier sent an unusable tracking number", "provider", provider)
		ev.TrackingNo = ""
	}
	b, err := u.Bookings.Find(ctx, provider, ev.Ref, ev.Reference, ev.TrackingNo)
	if err == nil {
		return u.bookingEvents(ctx, b, []shipping.Event{*ev}, nil)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return internal(ctx, "failed to find booking", err)
	}
	step := entity.ValidShipmentStep(ev.Status)
	if !step && ev.Status != shipping.StatusDelivered {
		return nil
	}
	o, err := u.byTracking(ctx, ev.CourierCode, ev.TrackingNo)
	if err != nil {
		return err
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if step {
			return u.courierStep(ctx, tx, cur, o.Shipment.TrackingNo, ev)
		}
		return u.courierDelivered(ctx, tx, cur)
	})
	return wrap(ctx, "failed to apply shipping notification", err)
}

// courierDelivered does nothing for an order that is not on its way: the
// report was sent twice, or the shopper or an admin was first.
func (u *Usecase) courierDelivered(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	if o.Status != entity.OrderShipped || !o.CanMove(entity.OrderDelivered, entity.ActorSystem) {
		return nil
	}
	if err := u.setStatus(ctx, tx, o, entity.OrderDelivered); err != nil {
		return err
	}
	return u.history(ctx, tx, o.ID, o.Status, entity.OrderDelivered, entity.ActorSystem, nil, deliveredByCourier)
}

// courierStep records where the parcel is. Reports may arrive late, even after
// the order was delivered: they still belong to its story.
func (u *Usecase) courierStep(ctx context.Context, tx *gorm.DB, o *entity.Order, trackingNo string, ev *shipping.Event) error {
	switch o.Status {
	case entity.OrderShipped, entity.OrderDelivered, entity.OrderCompleted:
	default:
		return nil
	}
	if o.Shipment == nil || o.Shipment.TrackingNo != trackingNo {
		// Corrected while the callback was on its way.
		return nil
	}
	at, now := ev.At, clock.Now()
	if at.IsZero() || at.After(now) {
		at = now
	}
	return u.Orders.AddShipmentEvent(ctx, tx, &entity.ShipmentEvent{OrderID: o.ID, TrackingNo: trackingNo,
		Status: ev.Status, Location: clip(ev.Location, maxStepLocation), Note: clip(ev.Note, maxStepNote),
		Source: entity.ShipmentFromCourier, HappenedAt: at})
}

// Track records a step of a parcel the store's own courier carries.
func (u *Usecase) Track(ctx context.Context, orderNo, adminID string, in usecase.TrackInput) (*entity.Order, error) {
	if !entity.ValidShipmentStep(in.Status) {
		return nil, invalid("status", "unknown step")
	}
	in.Location, in.Note = strings.TrimSpace(in.Location), strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Location) > maxStepLocation {
		return nil, invalid("location", "max 120 characters")
	}
	if utf8.RuneCountInString(in.Note) > maxStepNote {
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
		if !cur.TrackedByStore() {
			return apperror.New(apperror.OrderInvalidTransition, "only a parcel on its way with the store's own courier is tracked by hand")
		}
		return u.Orders.AddShipmentEvent(ctx, tx, &entity.ShipmentEvent{OrderID: cur.ID, TrackingNo: cur.Shipment.TrackingNo,
			Status: in.Status, Location: in.Location, Note: in.Note, Source: entity.ShipmentFromAdmin,
			AdminID: &adminID, HappenedAt: clock.Now()})
	})
	if err != nil {
		return nil, wrap(ctx, "failed to record shipment step", err)
	}
	return u.AdminGet(ctx, o.OrderNo)
}

// clip makes a courier's text fit: one line of at most n characters.
func clip(s string, n int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (u *Usecase) FindByTracking(ctx context.Context, provider, trackingNo string) (*entity.Order, error) {
	if t, err := cleanTracking(trackingNo); err == nil && t != "" {
		// Booked and not collected yet: no shipment carries the number so far.
		b, err := u.Bookings.Find(ctx, provider, "", "", t)
		if err == nil {
			o, err := u.Orders.Head(ctx, b.OrderID)
			if err != nil {
				return nil, internal(ctx, "failed to load order", err)
			}
			return u.AdminGet(ctx, o.OrderNo)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, internal(ctx, "failed to find booking", err)
		}
	}
	return u.byTracking(ctx, "", trackingNo)
}

func (u *Usecase) byTracking(ctx context.Context, courierCode, trackingNo string) (*entity.Order, error) {
	// As typed or copied; stored numbers went through the same cleaning.
	tracking, err := cleanTracking(trackingNo)
	if err != nil || tracking == "" {
		return nil, errOrderNotFound()
	}
	no, err := u.Orders.NoByTracking(ctx, courierCode, tracking)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errOrderNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to find tracking number", err)
	}
	o, err := u.Orders.FindByNo(ctx, nil, no)
	if err != nil {
		return nil, internal(ctx, "failed to load order", err)
	}
	return o, nil
}
