package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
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
	if err := u.checkMethod(ctx, method); err != nil {
		return nil, err
	}
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	if o.Status != entity.OrderPendingPayment {
		return nil, apperror.New(apperror.OrderInvalidTransition, "this order is not waiting for payment")
	}
	if o.Payment.UnderReview() {
		if method == "" || method == *o.Payment.Method {
			return o.Payment, nil
		}
		return nil, errTransferReview()
	}
	now := clock.Now()
	if !now.Before(o.ExpiresAt) {
		return nil, apperror.New(apperror.OrderExpired, "the time to pay this order is over")
	}
	if o.Total.IsZero() {
		// Its bill is the others'.
		if o, err = u.billed(ctx, o); err != nil {
			return nil, err
		}
	}
	if p := o.Payment; p != nil && p.Status == entity.PaymentPending && now.Before(p.ExpiresAt) &&
		(p.RedirectURL != "" || p.Code != "" || p.Transfer != nil) && (method == "" || p.Method != nil && *p.Method == method) {
		return p, nil
	}
	if method == "" && len(u.PaymentOptions(ctx).Methods) > 0 {
		return nil, invalid("payment_method", "required")
	}
	bill, err := u.Orders.OfCheckout(ctx, nil, o.CheckoutID)
	if err != nil {
		return nil, internal(ctx, "failed to load orders", err)
	}
	return u.startPayment(ctx, payable(bill), method, locale, o.ExpiresAt)
}

// billed is an order of the same checkout with something to pay.
func (u *Usecase) billed(ctx context.Context, o *entity.Order) (*entity.Order, error) {
	bill, err := u.Orders.OfCheckout(ctx, nil, o.CheckoutID)
	if err != nil {
		return nil, internal(ctx, "failed to load orders", err)
	}
	return lead(bill), nil
}

// checkMethod accepts no method (chosen later, or on the gateway's page) or
// one the gateway offers. With nothing connected no order is taken at all.
func (u *Usecase) checkMethod(ctx context.Context, code string) error {
	if code == "" {
		if _, err := u.Gateways.For(""); err != nil && len(u.PaymentOptions(ctx).Methods) == 0 {
			return errNoPayment()
		}
		return nil
	}
	if _, ok := u.PaymentOptions(ctx).Find(code); !ok {
		return invalid("payment_method", "unknown")
	}
	return nil
}

// startPayment opens a new attempt at the gateway for one or more orders of a
// checkout that are paid together; each attempt has its own
// invoice number because providers refuse to reuse one. An attempt still open
// is closed: the shopper sees one code at a time. Money sent to an old code
// anyway is still accepted, or flagged for a refund (see fill).
func (u *Usecase) startPayment(ctx context.Context, orders []*entity.Order, method, locale string, expires time.Time) (*entity.Payment, error) {
	o := orders[0]
	if id, ok := entity.TransferAccountID(method); ok {
		return u.startTransfer(ctx, o, id, expires)
	}
	if method == payment.MethodOnline {
		method = ""
	}
	for _, x := range orders {
		// The code belongs to a transfer chosen before.
		withCode(x, decimal.Zero)
	}
	gateway, err := u.Gateways.For(method)
	if err != nil {
		logger.ErrorCtx(ctx, "no gateway takes this payment", "order", o.OrderNo, "method", method)
		return nil, errNoPayment()
	}
	n, err := u.Payments.CountForCheckout(ctx, nil, o.CheckoutID)
	if err != nil {
		return nil, internal(ctx, "failed to count payments", err)
	}
	p := &entity.Payment{
		CheckoutID: o.CheckoutID,
		Provider:   gateway.Name(),
		InvoiceNo:  fmt.Sprintf("%s-P%d", o.OrderNo, n+1),
		Amount:     billOf(orders),
		Status:     entity.PaymentPending,
		ExpiresAt:  expires,
	}
	for _, o := range orders {
		p.Parts = append(p.Parts, entity.PaymentPart{OrderID: o.ID, Amount: o.Total})
	}
	if method != "" {
		p.Method = &method
	}
	co, err := gateway.CreateCheckout(ctx, payment.CheckoutRequest{
		Method:    method,
		InvoiceNo: p.InvoiceNo,
		Amount:    p.Amount,
		ExpiresAt: expires,
		Customer:  payment.Customer{Name: o.ContactName, Email: o.Email, Phone: o.Phone},
		Items:     itemised(orders),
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
		// The checkout and its orders before their payments, everywhere.
		_, bill, err := u.lockBill(ctx, tx, o)
		if err != nil {
			return err
		}
		if err := u.dropCodes(ctx, tx, bill); err != nil {
			return err
		}
		for _, cur := range bill {
			if !p.PartOf(cur.ID).IsPositive() {
				continue
			}
			if !cur.AwaitsPayment() {
				return apperror.New(apperror.OrderInvalidTransition, "this order is not waiting for payment")
			}
			if err := u.Payments.ExpirePending(ctx, tx, cur.ID, clock.Now()); err != nil {
				return err
			}
		}
		return u.Payments.Create(ctx, tx, p)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save payment", err)
	}
	return p, nil
}

// itemised is what the payment page lists; gateways want it to add up to the amount.
func itemised(orders []*entity.Order) []payment.Item {
	var items []payment.Item
	shipping, discount := decimal.Zero, decimal.Zero
	for _, o := range orders {
		for _, it := range o.Items {
			name := it.ProductName
			if it.VariantLabel != "" {
				name += " (" + it.VariantLabel + ")"
			}
			items = append(items, payment.Item{Name: name, Price: it.Price, Quantity: it.Quantity})
		}
		shipping, discount = shipping.Add(o.ShippingCost), discount.Add(o.Discount)
	}
	if shipping.IsPositive() {
		items = append(items, payment.Item{Name: "Ongkos kirim", Price: shipping, Quantity: 1})
	}
	if discount.IsPositive() {
		items = append(items, payment.Item{Name: "Potongan", Price: discount.Neg(), Quantity: 1})
	}
	return items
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
	bill, err := u.Orders.OfCheckout(ctx, nil, p.CheckoutID)
	if err != nil {
		return nil, nil, internal(ctx, "failed to load order", err)
	}
	for _, o := range bill {
		if p.PartOf(o.ID).IsPositive() {
			return o, p, nil
		}
	}
	return nil, nil, errOrderNotFound()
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

// apply moves the payment and its orders to what the event says. Seen events
// change nothing, so a provider may resend freely.
func (u *Usecase) apply(ctx context.Context, tx *gorm.DB, provider string, ev *payment.Event) error {
	seen, err := u.Payments.FindByInvoice(ctx, nil, provider, ev.InvoiceNo)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperror.New(apperror.NotFound, "unknown invoice")
	}
	if err != nil {
		return err
	}
	// The checkout and its orders before their payments: expiring and
	// cancelling hold them when they close those.
	bill, err := u.Orders.OfCheckout(ctx, tx, seen.CheckoutID)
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
		return u.settle(ctx, tx, bill, p, now)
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

// settle completes the orders a paid attempt pays for, each by itself: one
// that can no longer be filled is refunded and the others go on (RFC 0027 §3).
func (u *Usecase) settle(ctx context.Context, tx *gorm.DB, bill []*entity.Order, p *entity.Payment, now time.Time) error {
	var first *entity.Order
	var filled, late []*entity.Order
	take := func(o *entity.Order) error {
		expired := o.Status == entity.OrderExpired
		ok, err := u.fill(ctx, tx, o, p)
		if err != nil || !ok {
			return err
		}
		filled = append(filled, o)
		if expired {
			late = append(late, o)
		}
		return nil
	}
	for _, o := range bill {
		if !p.PartOf(o.ID).IsPositive() {
			continue
		}
		if first == nil {
			first = o
		}
		if err := take(o); err != nil {
			return err
		}
	}
	if first == nil {
		return fmt.Errorf("payment %s pays for no order", p.InvoiceNo)
	}
	// What cost nothing waited for the rest of the bill.
	for _, o := range bill {
		if len(filled) > 0 && o.Total.IsZero() && !o.COD && (o.Status == entity.OrderPendingPayment || o.Status == entity.OrderExpired) {
			if err := take(o); err != nil {
				return err
			}
		}
	}
	// Last, what every order shares: the promotions' counters, the account's
	// balance and the invoice counter. The promotions of a late order went back
	// when it expired; the price it paid stands.
	for _, o := range late {
		if err := u.Promotions.Reclaim(ctx, tx, o); err != nil {
			return err
		}
	}
	if err := u.Money.Received(ctx, tx, first, p); err != nil {
		return err
	}
	for _, o := range filled {
		if err := u.invoice(ctx, tx, o, now); err != nil {
			return err
		}
	}
	return nil
}

// fill completes one order: the reservation becomes a sale (filled). Money
// that arrives too late, or twice, is flagged for a refund; settle does what
// is shared between orders.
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
		return true, u.paid(ctx, tx, o, "paid after expiry: "+p.InvoiceNo)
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
	ok, err := u.advance(ctx, tx, o, entity.OrderPaid, at)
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
	if o.Total.IsZero() {
		return nil // Nothing was paid for it.
	}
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
	}, func(tx *gorm.DB, id string) error {
		bill, err := u.Orders.OfCheckout(ctx, tx, id)
		if err != nil {
			return err
		}
		return u.closeBill(ctx, tx, bill, entity.OrderExpired, entity.ActorSystem, nil, "not paid in time")
	})
}

// eachDue does a job for every order (or checkout) next finds, the longest due
// first; next has locked it. An order that fails is logged and passed over until the next run, so it never
// holds up those behind it; err then tells that some are left.
func (u *Usecase) eachDue(ctx context.Context, what string, next func(tx *gorm.DB, skip []string) (string, error),
	do func(tx *gorm.DB, id string) error) (n int, err error) {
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
			return do(tx, id)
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
