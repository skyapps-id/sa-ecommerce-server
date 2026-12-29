package order

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/shipping"
)

// deliveredByCourier is the history note of a delivery the courier reported.
const deliveredByCourier = "delivered by courier"

func (u *Usecase) HandleShippingNotification(ctx context.Context, provider string, n shipping.Notification) error {
	if provider != u.Carrier.Name() {
		return apperror.New(apperror.NotFound, "unknown shipping provider")
	}
	ev, err := u.Carrier.ParseNotification(ctx, n)
	if errors.Is(err, shipping.ErrInvalidSignature) {
		logger.WarnCtx(ctx, "shipping notification with a bad signature", "provider", provider)
		return apperror.New(apperror.ShippingSignatureInvalid, "invalid signature")
	}
	if err != nil {
		logger.WarnCtx(ctx, "unreadable shipping notification", "provider", provider, "error", err)
		return apperror.New(apperror.InvalidRequest, "unreadable notification")
	}
	if ev.Status != shipping.StatusDelivered {
		return nil
	}
	o, err := u.byTracking(ctx, ev.CourierCode, ev.TrackingNo)
	if err != nil {
		return err
	}
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if cur.Status != entity.OrderShipped || !cur.CanMove(entity.OrderDelivered, entity.ActorSystem) {
			// Sent twice, or the shopper or an admin was first.
			return nil
		}
		if err := u.setStatus(ctx, tx, cur, entity.OrderDelivered); err != nil {
			return err
		}
		return u.history(ctx, tx, cur.ID, cur.Status, entity.OrderDelivered, entity.ActorSystem, nil, deliveredByCourier)
	})
	return wrap(ctx, "failed to apply shipping notification", err)
}

func (u *Usecase) FindByTracking(ctx context.Context, trackingNo string) (*entity.Order, error) {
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
