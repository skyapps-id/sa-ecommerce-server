package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
)

// maxFailedPerRun ends a run early: this many failures are not about single orders.
const maxFailedPerRun = 100

func (u *Usecase) Pay(ctx context.Context, orderNo string, access usecase.OrderAccess, method, locale string) (*entity.Payment, error) {
	if err := u.checkMethod(method); err != nil {
		return nil, err
	}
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
	if p := o.Payment; p != nil && p.Status == entity.PaymentPending && now.Before(p.ExpiresAt) &&
		(p.RedirectURL != "" || p.Code != "") && (method == "" || p.Method != nil && *p.Method == method) {
		return p, nil
	}
	if method == "" && len(u.PaymentOptions().Methods) > 0 {
		return nil, invalid("payment_method", "required")
	}
	return u.startPayment(ctx, o, method, locale, o.ExpiresAt)
}

// checkMethod accepts no method (chosen later, or on the gateway's page) or
// one the gateway offers. With nothing connected no order is taken at all.
func (u *Usecase) checkMethod(code string) error {
	if code == "" {
		if _, err := u.Gateways.For(""); err != nil && len(u.PaymentOptions().Methods) == 0 {
			return errNoPayment()
		}
		return nil
	}
	if _, ok := u.PaymentOptions().Find(code); !ok {
		return invalid("payment_method", "unknown")
	}
	return nil
}

// startPayment opens a new attempt at the gateway; each attempt has its own
// invoice number because providers refuse to reuse one. An attempt still open
// is closed: the shopper sees one code at a time. Money sent to an old code
// anyway is still accepted, or flagged for a refund (see fill).
func (u *Usecase) startPayment(ctx context.Context, o *entity.Order, method, locale string, expires time.Time) (*entity.Payment, error) {
	gateway, err := u.Gateways.For(method)
	if err != nil {
		logger.ErrorCtx(ctx, "no gateway takes this payment", "order", o.OrderNo, "method", method)
		return nil, errNoPayment()
	}
	n, err := u.Payments.CountForOrder(ctx, nil, o.ID)
	if err != nil {
		return nil, internal(ctx, "failed to count payments", err)
	}
	p := &entity.Payment{
		OrderID:   o.ID,
		Provider:  gateway.Name(),
		InvoiceNo: fmt.Sprintf("%s-P%d", o.OrderNo, n+1),
		Amount:    o.Total,
		Status:    entity.PaymentPending,
		ExpiresAt: expires,
	}
	if method != "" {
		p.Method = &method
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
	if o.Discount.IsPositive() {
		// Gateways want the items to add up to the amount.
		items = append(items, payment.Item{Name: "Potongan", Price: o.Discount.Neg(), Quantity: 1})
	}
	co, err := gateway.CreateCheckout(ctx, payment.CheckoutRequest{
		Method:    method,
		InvoiceNo: p.InvoiceNo,
		Amount:    o.Total,
		ExpiresAt: expires,
		Customer:  payment.Customer{Name: o.ContactName, Email: o.Email, Phone: o.Phone},
		Items:     items,
		ReturnURL: u.returnURL(o, locale),
		Locale:    locale,
	})
	if err != nil {
		logger.ErrorCtx(ctx, "payment gateway failed", "provider", gateway.Name(), "order", o.OrderNo, "error", err)
		return nil, errNoPayment()
	}
	p.RedirectURL, p.CodeKind, p.Code = co.RedirectURL, co.CodeKind, co.Code
	if co.ProviderRef != "" {
		p.ProviderRef = &co.ProviderRef
	}
	if !co.ExpiresAt.IsZero() && co.ExpiresAt.Before(p.ExpiresAt) {
		p.ExpiresAt = co.ExpiresAt
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		// The order before its payments, everywhere.
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if !cur.AwaitsPayment() {
			return apperror.New(apperror.OrderInvalidTransition, "this order is not waiting for payment")
		}
		if err := u.Payments.ExpirePending(ctx, tx, o.ID, clock.Now()); err != nil {
			return err
		}
		return u.Payments.Create(ctx, tx, p)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save payment", err)
	}
	return p, nil
}

func errNoPayment() error {
	return apperror.New(apperror.PaymentUnavailable, "payment is unavailable right now; try again shortly")
}

// ReturnURL is the store's order page in the shopper's language.
func (u *Usecase) returnURL(o *entity.Order, locale string) string {
	prefix := ""
	if locale == "en" {
		prefix = "/en"
	}
	return strings.TrimRight(u.cfg.FrontURL, "/") + prefix + "/orders/" + o.OrderNo
}

func (u *Usecase) FindPayment(ctx context.Context, provider, invoiceNo string) (*entity.Order, *entity.Payment, error) {
	p, err := u.Payments.FindByInvoice(ctx, nil, provider, invoiceNo)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, errOrderNotFound()
	}
	if err != nil {
		return nil, nil, internal(ctx, "failed to load payment", err)
	}
	// The last "-P": an order number may contain one too.
	o, err := u.Orders.FindByNo(ctx, nil, p.InvoiceNo[:max(strings.LastIndex(p.InvoiceNo, "-P"), 0)])
	if err != nil {
		return nil, nil, internal(ctx, "failed to load order", err)
	}
	return o, p, nil
}

func (u *Usecase) FindPaymentByCode(ctx context.Context, provider, code string) (*entity.Order, *entity.Payment, error) {
	// As copied or typed: a virtual account number may be grouped with spaces.
	code = strings.ToUpper(strings.Join(strings.Fields(code), ""))
	inv, err := u.Payments.InvoiceByCode(ctx, provider, code)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, errOrderNotFound()
	}
	if err != nil {
		return nil, nil, internal(ctx, "failed to find payment code", err)
	}
	return u.FindPayment(ctx, provider, inv)
}

func (u *Usecase) HandlePaymentNotification(ctx context.Context, provider string, n payment.Notification) error {
	gateway, ok := u.Gateways.Named(provider)
	if !ok {
		return apperror.New(apperror.NotFound, "unknown payment provider")
	}
	note := &entity.PaymentNotification{Provider: provider, Payload: jsonPayload(n.Body)}
	ev, perr := gateway.ParseNotification(ctx, n)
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

	applyErr := u.inTx(ctx, func(tx *gorm.DB) error { return u.apply(ctx, tx, provider, ev) })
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
func (u *Usecase) apply(ctx context.Context, tx *gorm.DB, provider string, ev *payment.Event) error {
	seen, err := u.Payments.FindByInvoice(ctx, nil, provider, ev.InvoiceNo)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperror.New(apperror.NotFound, "unknown invoice")
	}
	if err != nil {
		return err
	}
	// The order before its payments: expiring and cancelling hold the order
	// when they close them.
	o, err := u.Orders.Lock(ctx, tx, seen.OrderID)
	if err != nil {
		return err
	}
	p, err := u.Payments.FindByInvoice(ctx, tx, provider, ev.InvoiceNo)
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
		filled, err := u.fill(ctx, tx, o, p)
		if err != nil {
			return err
		}
		// Last: the account's balance row and the invoice counter are shared by
		// every order.
		if err := u.Money.Received(ctx, tx, o, p); err != nil {
			return err
		}
		if !filled {
			return nil
		}
		return u.invoice(ctx, tx, o, now)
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

// fill completes the order a paid attempt belongs to: the reservation becomes
// a sale (filled). Money that arrives too late, or twice, is flagged for a refund.
func (u *Usecase) fill(ctx context.Context, tx *gorm.DB, o *entity.Order, p *entity.Payment) (filled bool, err error) {
	switch o.Status {
	case entity.OrderPendingPayment:
		if err := u.Stock.Issue(ctx, tx, o); err != nil {
			return false, err
		}
		return true, u.paid(ctx, tx, o, "paid: "+p.InvoiceNo)
	case entity.OrderExpired:
		// A flash price belonged to its session and the quota went back when
		// the order expired: the money goes back instead (RFC 0009 §3).
		if o.HasFlashItems() {
			return false, u.refund(ctx, tx, o, "paid after expiry, flash sale price: "+p.InvoiceNo)
		}
		// Late payment (RFC 0004 §5): fill it if the stock is still there.
		// Reserve holds every item or nothing.
		short, err := u.Stock.Reserve(ctx, tx, o)
		if err != nil {
			return false, err
		}
		if short != "" {
			return false, u.refund(ctx, tx, o, "paid after expiry, out of stock: "+p.InvoiceNo)
		}
		if err := u.Stock.Issue(ctx, tx, o); err != nil {
			return false, err
		}
		if err := u.paid(ctx, tx, o, "paid after expiry: "+p.InvoiceNo); err != nil {
			return false, err
		}
		// Its promotions went back when it expired; the price it paid stands.
		return true, u.Promotions.Reclaim(ctx, tx, o)
	case entity.OrderConfirmed, entity.OrderProcessing, entity.OrderShipped:
		if o.Owes() {
			return true, u.paidAtDoor(ctx, tx, o, "paid: "+p.InvoiceNo, nil)
		}
	}
	// Cancelled, or already paid by another attempt.
	return false, u.refund(ctx, tx, o, "payment for a "+string(o.Status)+" order: "+p.InvoiceNo)
}

// invoice numbers a newly paid order's bill. A late second payment gets none.
func (u *Usecase) invoice(ctx context.Context, tx *gorm.DB, o *entity.Order, at time.Time) error {
	no, err := u.Documents.Next(ctx, tx, entity.DocSalesInvoice, at.In(jakarta))
	if err != nil {
		return err
	}
	return u.Orders.CreateInvoice(ctx, tx, &entity.Invoice{OrderID: o.ID, Number: no, IssuedAt: at})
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
	if err := u.history(ctx, tx, o.ID, o.Status, entity.OrderPaid, entity.ActorSystem, nil, note); err != nil {
		return err
	}
	return u.Mail.Order(ctx, tx, entity.EmailOrderPaid, o, "")
}

func (u *Usecase) refund(ctx context.Context, tx *gorm.DB, o *entity.Order, note string) error {
	logger.WarnCtx(ctx, "payment needs a refund", "order", o.OrderNo, "note", note)
	if err := u.needRefund(ctx, tx, o); err != nil {
		return err
	}
	if err := u.history(ctx, tx, o.ID, o.Status, o.Status, entity.ActorSystem, nil, "needs refund: "+note); err != nil {
		return err
	}
	return u.Mail.Order(ctx, tx, entity.EmailRefundDue, o, "")
}

func (u *Usecase) ExpireDue(ctx context.Context) (int, error) {
	return u.eachDue(ctx, "expire", func(tx *gorm.DB, skip []string) (string, error) {
		return u.Orders.DueForExpiry(ctx, tx, clock.Now(), skip)
	}, func(tx *gorm.DB, o *entity.Order) error {
		return u.close(ctx, tx, o, entity.OrderExpired, entity.ActorSystem, nil, "not paid in time")
	})
}

// eachDue does a job for every order next finds, the longest due first. An
// order that fails is logged and passed over until the next run, so it never
// holds up those behind it; err then tells that some are left.
func (u *Usecase) eachDue(ctx context.Context, what string, next func(tx *gorm.DB, skip []string) (string, error),
	do func(tx *gorm.DB, o *entity.Order) error) (n int, err error) {
	var failed []string
	var last error
	for len(failed) < maxFailedPerRun {
		id := "" // set again by every try
		// One order per transaction: each touches rows that every checkout
		// wants, so they are held for as short as possible.
		err := u.inTx(ctx, func(tx *gorm.DB) (err error) {
			if id, err = next(tx, failed); err != nil || id == "" {
				return err
			}
			o, err := u.Orders.Lock(ctx, tx, id)
			if err != nil {
				return err
			}
			return do(tx, o)
		})
		switch {
		case err != nil && (id == "" || ctx.Err() != nil):
			// Not about one order: the database is away, or the server stops.
			return n, internal(ctx, "failed to "+what+" orders", err)
		case err != nil:
			logger.ErrorCtx(ctx, "order passed over", "job", what, "order_id", id, "error", apperror.Cause(err))
			failed, last = append(failed, id), err
			continue
		case id == "":
			if last != nil {
				last = internal(ctx, fmt.Sprintf("failed to %s %d orders", what, len(failed)), last)
			}
			return n, last
		}
		n++
	}
	return n, internal(ctx, "too many orders failed to "+what, last)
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
