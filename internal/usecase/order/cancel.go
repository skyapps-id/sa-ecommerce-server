package order

import (
	"context"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
)

// maxCancelRequests bounds the admin's count of open cancel requests.
const maxCancelRequests = 100

// Cancelling (RFC 0004 §4). Until the store starts packing, the shopper
// cancels by themselves; from then on they ask, and the store answers. Before
// it is paid, a checkout is cancelled as a whole; after that each order is on
// its own (RFC 0027 §3).

func (u *Usecase) Cancel(ctx context.Context, orderNo string, access usecase.OrderAccess, in usecase.CancelInput) (*entity.Order, error) {
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	// Checked before the transaction: a typed account may be saved with the
	// customer. One given for an unpaid order counts too, in case the payment
	// arrives first.
	var account *entity.RefundBankAccount
	if refundable(o) {
		if _, err := cleanReason(in.Reason); err != nil {
			return nil, err
		}
		if in.RefundAccount == nil {
			return nil, errRefundAccountRequired()
		}
	}
	if in.RefundAccount != nil {
		if account, err = u.refundAccount(ctx, ownerOf(o, access), *in.RefundAccount); err != nil {
			return nil, err
		}
	}
	var actorID *string
	if access.CustomerID != "" {
		actorID = &access.CustomerID
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, bill, err := u.lockBill(ctx, tx, o)
		if err != nil {
			return err
		}
		switch {
		case cur.Payment.UnderReview():
			return errTransferReview()
		case cur.Status == entity.OrderPendingPayment:
			return u.closeBill(ctx, tx, bill, entity.OrderCancelled, entity.ActorCustomer, actorID, "")
		case cur.CanMove(entity.OrderCancelled, entity.ActorCustomer):
			reason, err := cleanReason(in.Reason)
			if err != nil {
				return err
			}
			if err := u.keepAccount(ctx, tx, cur, account); err != nil {
				return err
			}
			// Nothing was packed: the items are still on the shelf.
			return u.cancelPaid(ctx, tx, cur, entity.ActorCustomer, actorID, reason, true)
		case cur.Status == entity.OrderProcessing:
			return u.requestCancel(ctx, tx, cur, actorID, in.Reason, account)
		}
		return apperror.New(apperror.OrderInvalidTransition, "this order can no longer be cancelled")
	})
	if err != nil {
		return nil, wrap(ctx, "failed to cancel order", err)
	}
	return u.Get(ctx, o.OrderNo, access)
}

// refundable: cancelling, or asking to, means money goes back.
func refundable(o *entity.Order) bool {
	return o.Total.IsPositive() && !o.Owes() && (o.CanMove(entity.OrderCancelled, entity.ActorCustomer) && o.Status.Underway() ||
		o.Status == entity.OrderProcessing && o.CancelRequest == nil)
}

// keepAccount saves where the money of a locked order goes. It has to be known
// by then: the order may have been paid between reading and locking it.
func (u *Usecase) keepAccount(ctx context.Context, tx *gorm.DB, o *entity.Order, a *entity.RefundBankAccount) error {
	if !o.Total.IsPositive() || o.Owes() {
		return nil
	}
	if a == nil {
		return errRefundAccountRequired()
	}
	return u.saveRefundAccount(ctx, tx, o, a)
}

// requestCancel asks the store to cancel an order it is packing. Asking again
// while it waits changes nothing.
func (u *Usecase) requestCancel(ctx context.Context, tx *gorm.DB, o *entity.Order, actorID *string, reason string,
	account *entity.RefundBankAccount) error {
	if o.CancelWaiting() {
		return nil
	}
	if o.CancelRequest != nil {
		return apperror.New(apperror.CancelRequestRejected, "the store already refused to cancel this order")
	}
	reason, err := cleanReason(reason)
	if err != nil {
		return err
	}
	if err := u.keepAccount(ctx, tx, o, account); err != nil {
		return err
	}
	if err := u.Orders.SaveCancelRequest(ctx, tx, &entity.CancelRequest{OrderID: o.ID, Status: entity.CancelPending,
		Reason: reason, CreatedAt: clock.Now()}); err != nil {
		return err
	}
	return u.history(ctx, tx, o.ID, o.Status, o.Status, entity.ActorCustomer, actorID, "cancel requested: "+reason)
}

func (u *Usecase) AdminCancel(ctx context.Context, orderNo, adminID string, in usecase.AdminCancelInput) (*entity.Order, error) {
	reason, err := cleanReason(in.Reason)
	if err != nil {
		return nil, err
	}
	return u.adminChange(ctx, orderNo, "failed to cancel order", func(tx *gorm.DB, cur *entity.Order) error {
		if !cur.CanMove(entity.OrderCancelled, entity.ActorAdmin) {
			return apperror.New(apperror.OrderInvalidTransition, "this order can no longer be cancelled")
		}
		if cur.Payment.UnderReview() {
			return errTransferReview()
		}
		if cur.Status.Underway() {
			// An open request is answered by this too.
			if err := u.decideCancel(ctx, tx, cur, entity.CancelApproved, adminID, ""); err != nil {
				return err
			}
			return u.cancelPaid(ctx, tx, cur, entity.ActorAdmin, &adminID, reason, in.Restock)
		}
		_, bill, err := u.lockBill(ctx, tx, cur)
		if err != nil {
			return err
		}
		for _, o := range bill {
			if err := u.Orders.SetCancelReason(ctx, tx, o.ID, reason); err != nil {
				return err
			}
		}
		// Unpaid: the reservations go back, as when the shopper cancels.
		return u.closeBill(ctx, tx, bill, entity.OrderCancelled, entity.ActorAdmin, &adminID, reason)
	})
}

func (u *Usecase) ApproveCancel(ctx context.Context, orderNo, adminID string, restock bool) (*entity.Order, error) {
	return u.adminChange(ctx, orderNo, "failed to approve cancellation", func(tx *gorm.DB, cur *entity.Order) error {
		if !cur.CancelWaiting() || !cur.CanMove(entity.OrderCancelled, entity.ActorAdmin) {
			return errNoCancelRequest()
		}
		if err := u.decideCancel(ctx, tx, cur, entity.CancelApproved, adminID, ""); err != nil {
			return err
		}
		return u.cancelPaid(ctx, tx, cur, entity.ActorAdmin, &adminID, cur.CancelRequest.Reason, restock)
	})
}

func (u *Usecase) RejectCancel(ctx context.Context, orderNo, adminID, answer string) (*entity.Order, error) {
	answer, err := cleanReason(answer)
	if err != nil {
		return nil, err
	}
	return u.adminChange(ctx, orderNo, "failed to reject cancellation", func(tx *gorm.DB, cur *entity.Order) error {
		if !cur.CancelWaiting() {
			return errNoCancelRequest()
		}
		if err := u.decideCancel(ctx, tx, cur, entity.CancelRejected, adminID, answer); err != nil {
			return err
		}
		if err := u.history(ctx, tx, cur.ID, cur.Status, cur.Status, entity.ActorAdmin, &adminID, "cancel rejected: "+answer); err != nil {
			return err
		}
		return u.Mail.Order(ctx, tx, entity.EmailCancelRefused, cur, answer)
	})
}

// decideCancel answers the order's open request; without one it does nothing.
func (u *Usecase) decideCancel(ctx context.Context, tx *gorm.DB, o *entity.Order, status, adminID, answer string) error {
	if !o.CancelWaiting() {
		return nil
	}
	now := clock.Now()
	r := *o.CancelRequest
	r.Status, r.Answer, r.DecidedAt, r.DecidedBy = status, answer, &now, &adminID
	return u.Orders.SaveCancelRequest(ctx, tx, &r)
}

// cancelPaid cancels a locked order whose stock is taken and that is not on
// its way: money it received goes back by hand, and the stock only if asked,
// since a packed item may no longer be sellable.
func (u *Usecase) cancelPaid(ctx context.Context, tx *gorm.DB, o *entity.Order, actor string, actorID *string, reason string, restock bool) error {
	if o.Booking.Waiting() {
		return apperror.New(apperror.CourierBooked, "a courier is booked for this order; cancel the courier first")
	}
	if err := u.Orders.SetCancelReason(ctx, tx, o.ID, reason); err != nil {
		return err
	}
	if err := u.setStatus(ctx, tx, o, entity.OrderCancelled); err != nil {
		return err
	}
	if o.OnTrip() {
		// Not on the road yet, or it would be SHIPPED.
		if err := u.Orders.LeaveTrip(ctx, tx, o.ID); err != nil {
			return err
		}
	}
	// Stock before the flash quota, as checkout takes them.
	if restock {
		if err := u.Stock.Restock(ctx, tx, o); err != nil {
			return err
		}
	}
	if err := u.releaseFlash(ctx, tx, o); err != nil {
		return err
	}
	// Nor may money still come in for it.
	if o.Owes() {
		if err := u.Payments.ExpirePending(ctx, tx, o.ID, clock.Now()); err != nil {
			return err
		}
	}
	// A free order received no money, nor did one to be paid at the door.
	if o.Total.IsPositive() && !o.Owes() {
		if err := u.needRefund(ctx, tx, o); err != nil {
			return err
		}
	}
	if err := u.history(ctx, tx, o.ID, o.Status, entity.OrderCancelled, actor, actorID, reason); err != nil {
		return err
	}
	if err := u.Mail.Order(ctx, tx, entity.EmailOrderCancelled, o, ""); err != nil {
		return err
	}
	return u.Promotions.Release(ctx, tx, o)
}

// adminChange runs change on the locked order and returns it as the admin sees it.
func (u *Usecase) adminChange(ctx context.Context, orderNo, failure string, change func(tx *gorm.DB, cur *entity.Order) error) (*entity.Order, error) {
	o, err := u.AdminGet(ctx, orderNo)
	if err != nil {
		return nil, err
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		return change(tx, cur)
	})
	if err != nil {
		return nil, wrap(ctx, failure, err)
	}
	return u.AdminGet(ctx, o.OrderNo)
}

func errNoCancelRequest() error {
	return apperror.New(apperror.OrderInvalidTransition, "this order has no cancel request waiting")
}

func cleanReason(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch n := utf8.RuneCountInString(s); {
	case n == 0:
		return "", invalid("reason", "required")
	case n > 300:
		return "", invalid("reason", "max 300 characters")
	}
	return s, nil
}
