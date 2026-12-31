package order

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/shipping"
)

// Booking a courier (RFC 0022 §4). The provider is never called while rows
// are locked: the wish is saved first, then the provider asked, then its
// answer saved. An answer that got lost leaves the booking "requested", and
// asking again uses the same reference.

const (
	bookTimeout = 45 * time.Second
	// bookAgainAfter is longer than bookTimeout: whoever asked first is done.
	bookAgainAfter = time.Minute
	// maxReference is the shortest limit among the providers.
	maxReference = 25

	pickedUpByCourier = "picked up by courier"
)

func (u *Usecase) CourierBookable(o *entity.Order) bool {
	_, booker := u.carrierOf(o)
	return booker != nil && o.Bookable()
}

// carrierOf is the carrier that brings the order: the one its price came
// from. An order older than that record goes to a carrier that has its
// courier. Both are nil when there is none, or it is not connected any more.
func (u *Usecase) carrierOf(o *entity.Order) (shipping.Carrier, shipping.Booker) {
	list := u.Carriers.All()
	if o.ShippingProvider != "" {
		c, ok := u.Carriers.Named(o.ShippingProvider)
		if !ok {
			return nil, nil
		}
		list = []shipping.Carrier{c}
	}
	for _, c := range list {
		if slices.ContainsFunc(c.Couriers(), func(k entity.Courier) bool { return k.Code == o.CourierCode }) {
			b, _ := c.(shipping.Booker)
			return c, b
		}
	}
	return nil, nil
}

func (u *Usecase) BookCourier(ctx context.Context, orderNo, adminID string) (*entity.Order, error) {
	o, err := u.AdminGet(ctx, orderNo)
	if err != nil {
		return nil, err
	}
	carrier, booker := u.carrierOf(o)
	if booker == nil {
		if o.IsPickup() || o.CourierCode == entity.CourierStore {
			return nil, apperror.New(apperror.OrderInvalidTransition, "this order is not brought by a provider's courier")
		}
		return nil, errNotBookable("the shipping provider of this courier is not connected; ship it by hand")
	}
	s, err := u.Shipping.Settings(ctx, o.BranchID)
	if err != nil {
		return nil, err
	}
	if g := s.Origin; !g.Configured() || g.ContactName == "" || g.Phone == "" || g.AddressLine == "" {
		return nil, errNotBookable("complete the origin address in the shipping settings first")
	}

	var b *entity.ShipmentBooking
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if cur.Booking.Waiting() && cur.Booking.Status != entity.BookingRequested {
			return apperror.New(apperror.CourierBooked, "a courier is already booked for this order")
		}
		if !cur.Bookable() {
			return apperror.New(apperror.OrderInvalidTransition, "a courier can only be booked while the order is being packed")
		}
		if cur.Booking.Waiting() {
			b = cur.Booking
			if b.Provider != carrier.Name() {
				return errNotBookable("this order was booked with another shipping provider")
			}
			if clock.Now().Sub(b.UpdatedAt) < bookAgainAfter {
				return apperror.New(apperror.CourierUnavailable, "the courier is being booked; wait a minute")
			}
			return u.Bookings.Update(ctx, tx, b) // Marks this try's time.
		}
		n, err := u.Bookings.CountForOrder(ctx, tx, cur.ID)
		if err != nil {
			return err
		}
		b = &entity.ShipmentBooking{OrderID: cur.ID, Provider: carrier.Name(), Status: entity.BookingRequested,
			Reference: bookingReference(cur.OrderNo, n+1), CreatedBy: &adminID}
		return u.Bookings.Create(ctx, tx, b)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save booking", err)
	}

	// It goes on when the admin closes the page: half a booking helps nobody.
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookTimeout)
	defer cancel()
	got, bookErr := booker.Book(callCtx, bookingRequest(o, s.Origin, b.Reference))
	saveCtx := context.WithoutCancel(ctx)

	var no *shipping.Refusal
	switch {
	case errors.As(bookErr, &no):
		b.Status, b.Error = entity.BookingFailed, clip(no.Reason, maxStepNote)
	case bookErr != nil:
		logger.ErrorCtx(ctx, "booking a courier failed", "provider", b.Provider, "order", o.OrderNo, "error", bookErr)
		b.Error = "no answer"
	default:
		b.Status, b.ProviderRef, b.Price, b.PickupAt, b.TrackURL, b.Error = entity.BookingBooked, got.Ref, got.Price, got.PickupAt, got.TrackURL, ""
		if b.TrackingNo, err = cleanTracking(got.TrackingNo); err != nil {
			b.TrackingNo = "" // The provider's next report brings a usable one.
		}
	}
	err = u.inTx(saveCtx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(saveCtx, tx, o.ID)
		if err != nil {
			return err
		}
		// A callback may have been faster than the answer.
		if now := cur.Booking; now != nil && now.ID == b.ID && now.Status != entity.BookingRequested {
			if b.Status != entity.BookingBooked {
				return nil
			}
			b.Status = now.Status
			if now.TrackingNo != "" {
				b.TrackingNo = now.TrackingNo
			}
		}
		if err := u.Bookings.Update(saveCtx, tx, b); err != nil {
			return err
		}
		if b.Status == entity.BookingFailed || b.Status == entity.BookingRequested {
			return nil
		}
		return u.history(saveCtx, tx, cur.ID, cur.Status, cur.Status, entity.ActorAdmin, &adminID,
			"courier booked: "+o.CourierName+" "+o.ServiceName+", "+orDash(b.TrackingNo))
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save booking", err)
	}
	if bookErr != nil {
		return nil, courierError(bookErr)
	}
	return u.AdminGet(ctx, o.OrderNo)
}

// bookingReference is the order number and which booking of it this is; a
// number too long for the providers is replaced by a hash of it.
func bookingReference(orderNo string, n int64) string {
	ref := fmt.Sprintf("%s-S%d", orderNo, n)
	if len(ref) <= maxReference && strings.IndexFunc(ref, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-')
	}) < 0 {
		return ref
	}
	h := sha256.Sum256([]byte(ref))
	return "S-" + strings.ToUpper(hex.EncodeToString(h[:10]))
}

func bookingRequest(o *entity.Order, from entity.ShippingOrigin, reference string) shipping.BookingRequest {
	a := o.Address
	req := shipping.BookingRequest{
		Reference: reference,
		Sender: shipping.Party{Name: from.ContactName, Phone: from.Phone, Address: from.AddressLine,
			Location: shipping.Location{PostalCode: from.PostalCode, RegionCode: from.RegionCode, Village: from.Village,
				District: from.District, City: from.City, Province: from.Province, Latitude: from.Latitude, Longitude: from.Longitude}},
		Recipient: shipping.Party{Name: a.RecipientName, Phone: a.Phone, Email: o.Email, Address: a.AddressLine, Note: a.Note,
			Location: shipping.Location{PostalCode: a.PostalCode, RegionCode: a.RegionCode, Village: a.Village,
				District: a.District, City: a.City, Province: a.Province, Latitude: a.Latitude, Longitude: a.Longitude}},
		CourierCode: o.CourierCode, ServiceCode: o.CourierService,
		WeightGram: o.TotalWeightGram, Value: o.Subtotal, Note: o.OrderNo,
	}
	for _, it := range o.Items {
		name := it.ProductName
		if it.VariantLabel != "" {
			name += " (" + it.VariantLabel + ")"
		}
		req.Items = append(req.Items, shipping.BookingItem{Name: name, SKU: it.SKU, Price: it.Price,
			Quantity: it.Quantity, WeightGram: it.WeightGram})
	}
	return req
}

func (u *Usecase) CancelCourier(ctx context.Context, orderNo, adminID, reason string) (*entity.Order, error) {
	reason, err := cleanReason(reason)
	if err != nil {
		return nil, err
	}
	o, booker, err := u.booked(ctx, orderNo)
	if err != nil {
		return nil, err
	}
	b := o.Booking
	if b.Status == entity.BookingRequested {
		return nil, apperror.New(apperror.CourierUnavailable, "it is not known whether the courier was booked; book again to find out")
	}
	if b.Status != entity.BookingBooked {
		return nil, apperror.New(apperror.OrderInvalidTransition, "this order has no courier to cancel")
	}
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookTimeout)
	defer cancel()
	if err := booker.CancelBooking(callCtx, refOf(b), reason); err != nil {
		logger.WarnCtx(ctx, "cancelling a courier failed", "provider", b.Provider, "order", o.OrderNo, "error", err)
		return nil, courierError(err)
	}
	saveCtx := context.WithoutCancel(ctx)
	err = u.inTx(saveCtx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(saveCtx, tx, o.ID)
		if err != nil {
			return err
		}
		now := cur.Booking
		if now == nil || now.ID != b.ID || !now.CanBecome(entity.BookingCancelled) {
			return nil // Its callback was faster.
		}
		now.Status, now.Error = entity.BookingCancelled, reason
		if err := u.Bookings.Update(saveCtx, tx, now); err != nil {
			return err
		}
		return u.history(saveCtx, tx, cur.ID, cur.Status, cur.Status, entity.ActorAdmin, &adminID, "courier cancelled: "+reason)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save cancelled booking", err)
	}
	return u.AdminGet(ctx, o.OrderNo)
}

func (u *Usecase) RefreshCourier(ctx context.Context, orderNo string) (*entity.Order, error) {
	o, booker, err := u.booked(ctx, orderNo)
	if err != nil {
		return nil, err
	}
	if !o.Booking.Open() {
		return nil, apperror.New(apperror.OrderInvalidTransition, "this order has no courier to ask about")
	}
	if err := u.askCourier(ctx, booker, o.Booking); err != nil {
		return nil, err
	}
	return u.AdminGet(ctx, o.OrderNo)
}

// booked loads an order and the carrier that has its latest booking.
func (u *Usecase) booked(ctx context.Context, orderNo string) (*entity.Order, shipping.Booker, error) {
	o, err := u.AdminGet(ctx, orderNo)
	if err != nil {
		return nil, nil, err
	}
	if o.Booking == nil {
		return nil, nil, apperror.New(apperror.OrderInvalidTransition, "no courier was booked for this order")
	}
	c, _ := u.Carriers.Named(o.Booking.Provider)
	booker, ok := c.(shipping.Booker)
	if !ok {
		return nil, nil, errNotBookable("the shipping provider of this booking is not connected any more")
	}
	return o, booker, nil
}

func (u *Usecase) askCourier(ctx context.Context, booker shipping.Booker, b *entity.ShipmentBooking) error {
	events, err := booker.TrackBooking(ctx, refOf(b))
	if err != nil {
		logger.WarnCtx(ctx, "asking about a parcel failed", "provider", b.Provider, "reference", b.Reference, "error", err)
		return courierError(err)
	}
	if len(events) == 0 {
		return nil
	}
	head, err := u.Orders.Head(ctx, b.OrderID)
	if err != nil {
		return internal(ctx, "failed to load order", err)
	}
	o, err := u.Orders.FindByNo(ctx, nil, head.OrderNo)
	if err != nil {
		return internal(ctx, "failed to load order", err)
	}
	var known []entity.ShipmentEvent
	if o.Shipment != nil {
		known = o.Shipment.Events
	}
	return u.bookingEvents(ctx, b, events, known)
}

const (
	courierCheckEvery = 30 * time.Minute
	courierCheckBatch = 10
	// courierCheckFor: nobody expects news of an older parcel.
	courierCheckFor = 45 * 24 * time.Hour
)

func (u *Usecase) CheckCouriers(ctx context.Context) (int, error) {
	asked := 0
	for _, c := range u.Carriers.All() {
		booker, ok := c.(shipping.Booker)
		if !ok {
			continue
		}
		now := clock.Now()
		list, err := u.Bookings.ClaimOpen(ctx, c.Name(), now.Add(-courierCheckEvery), now.Add(-courierCheckFor), courierCheckBatch)
		if err != nil {
			return asked, internal(ctx, "failed to list open bookings", err)
		}
		for i := range list {
			// Logged where it fails; the next round tries again.
			_ = u.askCourier(ctx, booker, &list[i])
		}
		asked += len(list)
	}
	return asked, nil
}

// bookingEvents applies what the provider said about a booked parcel, in
// order. known are steps already saved: what is asked for later repeats what
// callbacks told, at slightly other times.
func (u *Usecase) bookingEvents(ctx context.Context, b *entity.ShipmentBooking, events []shipping.Event, known []entity.ShipmentEvent) error {
	err := u.inTx(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, b.OrderID)
		if err != nil {
			return err
		}
		if cur.Booking == nil || cur.Booking.ID != b.ID {
			return nil // An older booking, replaced since.
		}
		for i := range events {
			if err := u.bookingEvent(ctx, tx, cur, &events[i], known); err != nil {
				return err
			}
		}
		return nil
	})
	return wrap(ctx, "failed to apply courier report", err)
}

// bookingEvent changes the locked order o as it goes.
func (u *Usecase) bookingEvent(ctx context.Context, tx *gorm.DB, o *entity.Order, ev *shipping.Event, known []entity.ShipmentEvent) error {
	b := o.Booking
	changed := false
	if t, err := cleanTracking(ev.TrackingNo); err == nil && t != "" && t != b.TrackingNo {
		if s := o.Shipment; s != nil && s.TrackingNo == numberOf(b) {
			moved := *s
			moved.TrackingNo = t
			if err := u.Orders.SaveShipment(ctx, tx, &moved); err != nil {
				return err
			}
			if err := u.Orders.MoveShipmentEvents(ctx, tx, o.ID, s.TrackingNo, t); err != nil {
				return err
			}
			o.Shipment = &moved
		}
		b.TrackingNo, changed = t, true
	}
	if ev.Ref != "" && b.ProviderRef == "" {
		b.ProviderRef, changed = ev.Ref, true
	}

	step := entity.ValidShipmentStep(ev.Status)
	to := map[string]string{shipping.StatusBooked: entity.BookingBooked, shipping.StatusDelivered: entity.BookingDelivered,
		shipping.StatusReturned: entity.BookingReturned, shipping.StatusCancelled: entity.BookingCancelled}[ev.Status]
	if step {
		to = entity.BookingPickedUp
	}
	news := to != "" && b.CanBecome(to)
	if news {
		b.Status, changed = to, true
		if to == entity.BookingBooked {
			b.Error = ""
		} else if to == entity.BookingCancelled || to == entity.BookingReturned {
			b.Error = clip(ev.Note, maxStepNote)
		}
	}
	if changed {
		if err := u.Bookings.Update(ctx, tx, b); err != nil {
			return err
		}
	}

	switch {
	case step || ev.Status == shipping.StatusDelivered:
		// Called off or sent back meanwhile: a late report changes nothing.
		if b.Status == entity.BookingCancelled || b.Status == entity.BookingFailed {
			return nil
		}
		if err := u.collected(ctx, tx, o); err != nil {
			return err
		}
		if !step {
			if err := u.courierDelivered(ctx, tx, o); err != nil {
				return err
			}
			if o.Status == entity.OrderShipped {
				o.Status = entity.OrderDelivered
			}
			return nil
		}
		if o.Shipment == nil || alreadyTold(known, ev) {
			return nil
		}
		return u.courierStep(ctx, tx, o, o.Shipment.TrackingNo, ev)
	case news && ev.Status == shipping.StatusCancelled:
		return u.history(ctx, tx, o.ID, o.Status, o.Status, entity.ActorSystem, nil, "courier cancelled: "+orDash(b.Error))
	case news && ev.Status == shipping.StatusReturned:
		return u.history(ctx, tx, o.ID, o.Status, o.Status, entity.ActorSystem, nil, "parcel returned: "+orDash(b.Error))
	}
	return nil
}

// numberOf is what a booked parcel travels under: until the courier gives a
// tracking number, the booking's own.
func numberOf(b *entity.ShipmentBooking) string {
	if b.TrackingNo != "" {
		return b.TrackingNo
	}
	return b.Reference
}

// collected ships a packed order: the courier has the parcel. That settles an
// open cancel request too.
func (u *Usecase) collected(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	if !o.CanMove(entity.OrderShipped, entity.ActorSystem) {
		return nil
	}
	if o.CancelWaiting() {
		const answer = "Paket sudah diambil kurir"
		now := clock.Now()
		r := *o.CancelRequest
		r.Status, r.Answer, r.DecidedAt = entity.CancelRejected, answer, &now
		if err := u.Orders.SaveCancelRequest(ctx, tx, &r); err != nil {
			return err
		}
		o.CancelRequest = &r
		if err := u.history(ctx, tx, o.ID, o.Status, o.Status, entity.ActorSystem, nil, "cancel rejected: "+answer); err != nil {
			return err
		}
		if err := u.Mail.Order(ctx, tx, entity.EmailCancelRefused, o, answer); err != nil {
			return err
		}
	}
	s := &entity.Shipment{OrderID: o.ID, CourierCode: o.CourierCode, CourierName: o.CourierName,
		ServiceName: o.ServiceName, TrackingNo: numberOf(o.Booking)}
	if err := u.Orders.SaveShipment(ctx, tx, s); err != nil {
		return err
	}
	if err := u.setStatus(ctx, tx, o, entity.OrderShipped); err != nil {
		return err
	}
	if err := u.history(ctx, tx, o.ID, o.Status, entity.OrderShipped, entity.ActorSystem, nil, pickedUpByCourier); err != nil {
		return err
	}
	o.Shipment, o.Status = s, entity.OrderShipped
	return u.Mail.Order(ctx, tx, entity.EmailOrderShipped, o, "")
}

// alreadyTold: a callback reported this step around the same time.
func alreadyTold(known []entity.ShipmentEvent, ev *shipping.Event) bool {
	return slices.ContainsFunc(known, func(k entity.ShipmentEvent) bool {
		return k.Status == ev.Status && (ev.At.IsZero() || k.HappenedAt.Sub(ev.At).Abs() < 2*time.Hour) &&
			(k.Note == "" || ev.Note == "" || k.Note == clip(ev.Note, maxStepNote))
	})
}

func refOf(b *entity.ShipmentBooking) shipping.BookingRef {
	return shipping.BookingRef{Ref: b.ProviderRef, Reference: b.Reference, TrackingNo: b.TrackingNo}
}

func errNotBookable(msg string) error { return apperror.New(apperror.CourierNotBookable, msg) }

// courierError tells an admin why: the provider's own words when it refused.
func courierError(err error) error {
	var no *shipping.Refusal
	if errors.As(err, &no) {
		return apperror.New(apperror.CourierRefused, "the courier provider refused: "+no.Reason).
			WithDetails(map[string]string{"reason": no.Reason})
	}
	return apperror.New(apperror.CourierUnavailable, "the courier provider did not answer; try again in a minute").WithCause(err)
}
