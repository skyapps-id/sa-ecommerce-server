package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
)

// expireBatch is how many orders one worker tick expires.
const expireBatch = 100

func (u *Usecase) Pay(ctx context.Context, orderNo string, access usecase.OrderAccess, locale string) (*entity.Payment, error) {
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	if o.Status != entity.OrderPendingPayment {
		return nil, apperror.New(apperror.OrderInvalidTransition, "this order is not waiting for payment")
	}
	now := clock.Now()
	if !now.Before(o.ExpiresAt) {
		return nil, apperror.New(apperror.OrderExpired, "the time to pay this order is over")
	}
	if p := o.Payment; p != nil && p.Status == entity.PaymentPending && now.Before(p.ExpiresAt) && p.RedirectURL != "" {
		return p, nil
	}
	return u.startPayment(ctx, o, locale)
}

// startPayment opens a new attempt at the gateway; each attempt has its own
// invoice number because providers refuse to reuse one.
func (u *Usecase) startPayment(ctx context.Context, o *entity.Order, locale string) (*entity.Payment, error) {
	n, err := u.Payments.CountForOrder(ctx, nil, o.ID)
	if err != nil {
		return nil, internal(ctx, "failed to count payments", err)
	}
	p := &entity.Payment{
		OrderID:   o.ID,
		Provider:  u.Gateway.Name(),
		InvoiceNo: fmt.Sprintf("%s-P%d", o.OrderNo, n+1),
		Amount:    o.Total,
		Status:    entity.PaymentPending,
		ExpiresAt: o.ExpiresAt,
	}
	items := make([]payment.Item, 0, len(o.Items)+1)
	for _, it := range o.Items {
		name := it.ProductName
		if it.VariantLabel != "" {
			name += " (" + it.VariantLabel + ")"
		}
		items = append(items, payment.Item{Name: name, Price: it.Price, Quantity: it.Quantity})
	}
	if o.ShippingCost.IsPositive() {
		items = append(items, payment.Item{Name: "Ongkos kirim", Price: o.ShippingCost, Quantity: 1})
	}
	co, err := u.Gateway.CreateCheckout(ctx, payment.CheckoutRequest{
		InvoiceNo: p.InvoiceNo,
		Amount:    o.Total,
		ExpiresAt: o.ExpiresAt,
		Customer:  payment.Customer{Name: o.ContactName, Email: o.Email, Phone: o.Phone},
		Items:     items,
		ReturnURL: u.returnURL(o, locale),
	})
	if err != nil {
		logger.ErrorCtx(ctx, "payment gateway failed", "provider", u.Gateway.Name(), "order", o.OrderNo, "error", err)
		return nil, apperror.New(apperror.PaymentUnavailable, "payment is unavailable right now; try again shortly")
	}
	p.RedirectURL = co.RedirectURL
	if co.ProviderRef != "" {
		p.ProviderRef = &co.ProviderRef
	}
	if !co.ExpiresAt.IsZero() && co.ExpiresAt.Before(p.ExpiresAt) {
		p.ExpiresAt = co.ExpiresAt
	}
	if err := u.Payments.Create(ctx, nil, p); err != nil {
		return nil, internal(ctx, "failed to save payment", err)
	}
	return p, nil
}

// ReturnURL is the store's order page in the shopper's language.
func (u *Usecase) returnURL(o *entity.Order, locale string) string {
	prefix := ""
	if locale == "en" {
		prefix = "/en"
	}
	return strings.TrimRight(u.cfg.FrontURL, "/") + prefix + "/orders/" + o.OrderNo
}

func (u *Usecase) FindPayment(ctx context.Context, invoiceNo string) (*entity.Order, *entity.Payment, error) {
	p, err := u.Payments.FindByInvoice(ctx, nil, u.Gateway.Name(), invoiceNo)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, errOrderNotFound()
	}
	if err != nil {
		return nil, nil, internal(ctx, "failed to load payment", err)
	}
	orderNo, _, _ := strings.Cut(p.InvoiceNo, "-P")
	o, err := u.Orders.FindByNo(ctx, nil, orderNo)
	if err != nil {
		return nil, nil, internal(ctx, "failed to load order", err)
	}
	return o, p, nil
}

func (u *Usecase) HandlePaymentNotification(ctx context.Context, provider string, n payment.Notification) error {
	if provider != u.Gateway.Name() {
		return apperror.New(apperror.NotFound, "unknown payment provider")
	}
	note := &entity.PaymentNotification{Provider: provider, Payload: jsonPayload(n.Body)}
	ev, perr := u.Gateway.ParseNotification(ctx, n)
	note.SignatureValid = !errors.Is(perr, payment.ErrInvalidSignature)
	if ev != nil {
		note.InvoiceNo = ev.InvoiceNo
	}
	if perr != nil {
		note.Error = perr.Error()
	}
	if err := u.Payments.RecordNotification(ctx, note); err != nil {
		return internal(ctx, "failed to record notification", err)
	}
	if errors.Is(perr, payment.ErrInvalidSignature) {
		logger.WarnCtx(ctx, "payment notification with a bad signature", "provider", provider)
		return apperror.New(apperror.PaymentSignatureInvalid, "invalid signature")
	}
	if perr != nil {
		return apperror.New(apperror.InvalidRequest, "unreadable notification")
	}

	applyErr := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error { return u.apply(ctx, tx, ev) })
	msg := ""
	if applyErr != nil {
		msg = applyErr.Error()
	}
	if err := u.Payments.FinishNotification(ctx, note.ID, clock.Now(), msg); err != nil {
		logger.ErrorCtx(ctx, "failed to mark notification", "error", err)
	}
	return wrap(ctx, "failed to apply payment", applyErr)
}

// apply moves the payment and its order to what the event says. Seen events
// change nothing, so a provider may resend freely.
func (u *Usecase) apply(ctx context.Context, tx *gorm.DB, ev *payment.Event) error {
	p, err := u.Payments.FindByInvoice(ctx, tx, u.Gateway.Name(), ev.InvoiceNo)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperror.New(apperror.NotFound, "unknown invoice")
	}
	if err != nil {
		return err
	}
	if !ev.Amount.Equal(p.Amount) {
		logger.WarnCtx(ctx, "payment amount mismatch", "invoice", p.InvoiceNo,
			"expected", p.Amount.String(), "got", ev.Amount.String())
		return apperror.New(apperror.PaymentAmountMismatch, "amount does not match the order")
	}
	if p.Status == entity.PaymentPaid {
		return nil
	}
	now := clock.Now()
	if ev.ProviderRef != "" {
		p.ProviderRef = &ev.ProviderRef
	}
	if ev.Method != "" {
		p.Method = &ev.Method
	}

	switch ev.Status {
	case payment.StatusPaid:
		p.Status, p.PaidAt = entity.PaymentPaid, &now
		if err := u.Payments.Update(ctx, tx, p); err != nil {
			return err
		}
		return u.settle(ctx, tx, p)
	case payment.StatusFailed, payment.StatusExpired:
		if p.Status != entity.PaymentPending {
			return nil
		}
		p.Status = entity.PaymentFailed
		if ev.Status == payment.StatusExpired {
			p.Status = entity.PaymentExpired
		}
		// The order keeps waiting: the shopper may try another way until it expires.
		return u.Payments.Update(ctx, tx, p)
	}
	return nil
}

// settle fills the order a paid attempt belongs to: the reservation becomes a
// sale. Money that arrives too late, or twice, is flagged for a refund.
func (u *Usecase) settle(ctx context.Context, tx *gorm.DB, p *entity.Payment) error {
	o, err := u.Orders.Lock(ctx, tx, p.OrderID)
	if err != nil {
		return err
	}
	switch o.Status {
	case entity.OrderPendingPayment:
		for _, it := range sortedItems(o.Items) {
			if err := u.Stock.Commit(ctx, tx, it.VariantID, it.Quantity); err != nil {
				return err
			}
			if err := u.record(ctx, tx, o, it.VariantID, -it.Quantity, -it.Quantity, entity.StockReasonOrderCommit); err != nil {
				return err
			}
		}
		return u.paid(ctx, tx, o, "paid: "+p.InvoiceNo)
	case entity.OrderExpired:
		// A flash price belonged to its session and the quota went back when
		// the order expired: the money goes back instead (RFC 0009 §3).
		if o.HasFlashItems() {
			return u.refund(ctx, tx, o, "paid after expiry, flash sale price: "+p.InvoiceNo)
		}
		// Late payment (RFC 0004 §5): fill it if the stock is still there.
		ok, err := u.reserveAll(ctx, tx, o)
		if err != nil {
			return err
		}
		if !ok {
			return u.refund(ctx, tx, o, "paid after expiry, out of stock: "+p.InvoiceNo)
		}
		for _, it := range sortedItems(o.Items) {
			if err := u.Stock.Commit(ctx, tx, it.VariantID, it.Quantity); err != nil {
				return err
			}
			if err := u.record(ctx, tx, o, it.VariantID, -it.Quantity, 0, entity.StockReasonOrderCommit); err != nil {
				return err
			}
		}
		return u.paid(ctx, tx, o, "paid after expiry: "+p.InvoiceNo)
	default:
		// Cancelled, or already paid by another attempt.
		return u.refund(ctx, tx, o, "payment for a "+string(o.Status)+" order: "+p.InvoiceNo)
	}
}

func (u *Usecase) paid(ctx context.Context, tx *gorm.DB, o *entity.Order, note string) error {
	at := clock.Now()
	ok, err := u.Orders.SetStatus(ctx, tx, o.ID, o.Status, entity.OrderPaid, at)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("order %s changed while being paid", o.OrderNo)
	}
	return u.history(ctx, tx, o.ID, o.Status, entity.OrderPaid, entity.ActorSystem, nil, note)
}

func (u *Usecase) refund(ctx context.Context, tx *gorm.DB, o *entity.Order, note string) error {
	logger.WarnCtx(ctx, "payment needs a refund", "order", o.OrderNo, "note", note)
	if err := u.Orders.MarkNeedsRefund(ctx, tx, o.ID); err != nil {
		return err
	}
	return u.history(ctx, tx, o.ID, o.Status, o.Status, entity.ActorSystem, nil, "needs refund: "+note)
}

// reserveAll holds every item again, or nothing: a partial hold is given back.
func (u *Usecase) reserveAll(ctx context.Context, tx *gorm.DB, o *entity.Order) (bool, error) {
	var held []entity.OrderItem
	for _, it := range sortedItems(o.Items) {
		ok, err := u.Stock.Reserve(ctx, tx, it.VariantID, it.Quantity)
		if err != nil {
			return false, err
		}
		if !ok {
			for _, h := range held {
				if err := u.Stock.Release(ctx, tx, h.VariantID, h.Quantity); err != nil {
					return false, err
				}
			}
			return false, nil
		}
		held = append(held, it)
	}
	return true, nil
}

func (u *Usecase) ExpireDue(ctx context.Context) (int, error) {
	n := 0
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		ids, err := u.Orders.DueForExpiry(ctx, tx, clock.Now(), expireBatch)
		if err != nil {
			return err
		}
		for _, id := range ids {
			o, err := u.Orders.Lock(ctx, tx, id)
			if err != nil {
				return err
			}
			if err := u.close(ctx, tx, o, entity.OrderExpired, entity.ActorSystem, nil, "not paid in time"); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	if err != nil {
		return 0, internal(ctx, "failed to expire orders", err)
	}
	return n, nil
}

// jsonPayload keeps a callback body for the jsonb column; a body that is not
// JSON is kept as a JSON string so nothing is lost.
func jsonPayload(body []byte) []byte {
	if json.Valid(body) {
		return body
	}
	b, _ := json.Marshal(string(body))
	return b
}
