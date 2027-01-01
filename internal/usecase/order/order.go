// Package order turns carts into orders and follows them through payment
// (RFC 0004 §4–5). Payment gateways and couriers sit behind ports, so the
// same logic serves the sandbox and any real provider.
package order

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.OrderUsecase = (*Usecase)(nil)

// Config holds what the order flow needs from the environment.
type Config struct {
	// PaymentTTL is how long an order waits for payment (RFC 0004 A8).
	PaymentTTL time.Duration
	// TokenSecret derives the access token that opens a guest's order.
	TokenSecret []byte
	// FrontURL is the store's base URL, for the page after paying.
	FrontURL string
	// CompleteAfter is how long a delivered order waits for the shopper
	// before it completes by itself (RFC 0004 §4: 3 days).
	CompleteAfter time.Duration
	// FlashPaymentTTL replaces PaymentTTL for an order with a flash sale item,
	// so unpaid orders do not hold the quota for long (RFC 0009: 30 minutes).
	FlashPaymentTTL time.Duration
}

type Deps struct {
	Orders   repository.OrderRepository
	Branches repository.BranchRepository
	Payments repository.PaymentRepository
	// Bookings are the couriers asked for (RFC 0022 §4).
	Bookings repository.BookingRepository
	Carts    repository.CartRepository
	Stock    usecase.OrderStock
	Flash    repository.FlashSaleRepository
	// Promotions price the cart and count their use (RFC 0018).
	Promotions usecase.OrderPromotions
	// Catalog shows what an ordered product is today.
	Catalog  usecase.ProductUsecase
	Accounts usecase.AccountUsecase
	Shipping usecase.ShippingUsecase
	// Gateways take payments; Carriers quote, collect and report on parcels.
	// Which ones are in use changes while the server runs (RFC 0022 §5).
	Gateways payment.Providers
	// Transfers are the store's own bank accounts (RFC 0030).
	Transfers usecase.TransferAccounts
	Carriers  shipping.Providers
	// Money books payments and refunds (RFC 0012 §5–6).
	Money usecase.OrderMoney
	// Loyalty gives points for completed orders (RFC 0015).
	Loyalty usecase.OrderLoyalty
	// Gate closes checkout while the website is only a catalog (RFC 0013).
	Gate    usecase.OrderGate
	Numbers usecase.OrderNumbers
	// Documents numbers the invoices.
	Documents usecase.DocNumbers
	// Mail tells the shopper (RFC 0020).
	Mail usecase.OrderMail
	// Journals gives a completed or cancelled order its journal (RFC 0017).
	Journals usecase.JournalPosting
	TM       usecase.TransactionManager
	Events   usecase.OrderEvents
}

type Usecase struct {
	Deps
	cfg    Config
	checks checkTimes
}

func NewUsecase(d Deps, cfg Config) *Usecase {
	if cfg.PaymentTTL <= 0 {
		cfg.PaymentTTL = 24 * time.Hour
	}
	if cfg.CompleteAfter <= 0 {
		cfg.CompleteAfter = 72 * time.Hour
	}
	if cfg.FlashPaymentTTL <= 0 {
		cfg.FlashPaymentTTL = 30 * time.Minute
	}
	return &Usecase{Deps: d, cfg: cfg}
}

// AccessToken is HMAC(secret, checkout id): nothing to store, the same token
// comes back when a lost response is retried, and it opens every order of the
// checkout.
func (u *Usecase) AccessToken(o *entity.Order) string {
	m := hmac.New(sha256.New, u.cfg.TokenSecret)
	m.Write([]byte("order:" + o.CheckoutID))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (u *Usecase) canOpen(o *entity.Order, access usecase.OrderAccess) bool {
	if o.CustomerID != nil && access.CustomerID != "" && *o.CustomerID == access.CustomerID {
		return true
	}
	return access.Token != "" && hmac.Equal([]byte(access.Token), []byte(u.AccessToken(o)))
}

func errOrderNotFound() error { return apperror.New(apperror.OrderNotFound, "order not found") }

// find loads an order the caller may open; anything else is "not found", so
// order numbers cannot be probed.
func (u *Usecase) find(ctx context.Context, orderNo string, access usecase.OrderAccess) (*entity.Order, error) {
	o, err := u.Orders.FindByNo(ctx, nil, strings.TrimSpace(orderNo))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errOrderNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to load order", err)
	}
	if !u.canOpen(o, access) {
		return nil, errOrderNotFound()
	}
	return o, nil
}

func (u *Usecase) Get(ctx context.Context, orderNo string, access usecase.OrderAccess) (*entity.Order, error) {
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	return u.withMoney(ctx, o)
}

func (u *Usecase) ListMine(ctx context.Context, f entity.CustomerOrderFilter) ([]entity.Order, bool, map[entity.OrderTab]int, error) {
	if _, ok := f.Tab.Statuses(); !ok {
		return nil, false, nil, apperror.New(apperror.ValidationFailed, "unknown tab").
			WithDetails(map[string]string{"tab": "one of to_pay, to_ship, to_receive, completed, cancelled"})
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit < 1 || f.Limit > 50 {
		f.Limit = 20
	}
	f.Query = strings.TrimSpace(f.Query)
	if utf8.RuneCountInString(f.Query) > 100 {
		f.Query = string([]rune(f.Query)[:100])
	}
	out, more, err := u.Orders.ListByCustomer(ctx, f)
	if err != nil {
		return nil, false, nil, internal(ctx, "failed to list orders", err)
	}
	counts, err := u.Orders.CountByTab(ctx, f.CustomerID, f.Query)
	if err != nil {
		return nil, false, nil, internal(ctx, "failed to count orders", err)
	}
	return out, more, counts, nil
}

func (u *Usecase) Watch(ctx context.Context, orderNo string, access usecase.OrderAccess) (<-chan struct{}, func(), error) {
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, nil, err
	}
	changes, stop := u.Events.Watch(o.ID)
	return changes, stop, nil
}

// maxTries bounds how often a transaction the database gave up on is run.
const maxTries = 3

// inTx runs fn in a transaction, again when PostgreSQL broke a deadlock with
// it: nothing of it was kept, and the shopper or gateway should not have to
// ask twice. Every lock is taken in one order (RFC 0010 §4), so this is only
// a safety net. fn must start afresh each time.
func (u *Usecase) inTx(ctx context.Context, fn func(tx *gorm.DB) error) error {
	for try := 1; ; try++ {
		err := u.TM.WithTransaction(ctx, fn)
		var pg *pgconn.PgError
		if try == maxTries || !errors.As(apperror.Cause(err), &pg) || pg.Code != "40P01" && pg.Code != "40001" {
			return err
		}
		logger.WarnCtx(ctx, "transaction repeated", "try", try, "error", pg.Message)
	}
}

// closeBill ends the unpaid orders of a checkout: one bill pays for all of
// them, so none can go on without the others. They must be locked.
func (u *Usecase) closeBill(ctx context.Context, tx *gorm.DB, orders []*entity.Order, to entity.OrderStatus, actor string, actorID *string, note string) error {
	// An admin of one branch may cancel the whole bill.
	ctx = branch.Everywhere(ctx)
	var closed []*entity.Order
	for _, o := range orders {
		if o.Status != entity.OrderPendingPayment {
			continue
		}
		if err := u.close(ctx, tx, o, to, actor, actorID, note); err != nil {
			return err
		}
		closed = append(closed, o)
	}
	// Last: promotions are shared by every order.
	for _, o := range closed {
		if err := u.Promotions.Release(ctx, tx, o); err != nil {
			return err
		}
	}
	return nil
}

// advance moves a locked order on; ok is false when it changed meanwhile. Every
// status change goes through it: a delivered order is a sale and has a journal,
// and so does the loss of a cancelled one. Payments,
// refunds and stock have theirs where they are booked.
func (u *Usecase) advance(ctx context.Context, tx *gorm.DB, o *entity.Order, to entity.OrderStatus, at time.Time) (ok bool, err error) {
	if ok, err = u.Orders.SetStatus(ctx, tx, o.ID, o.Status, to, at); err != nil || !ok {
		return ok, err
	}
	switch {
	case to == entity.OrderDelivered:
		err = u.Journals.Post(ctx, tx, entity.LedgerOrderDelivered, o.ID)
	case to == entity.OrderCancelled && o.TookStock():
		err = u.Journals.Post(ctx, tx, entity.LedgerOrderCancelled, o.ID)
	}
	return err == nil, err
}

// close ends an unpaid order (EXPIRED or CANCELLED): the reservation goes
// back, pending payment attempts expire. closeBill gives back the promotions.
func (u *Usecase) close(ctx context.Context, tx *gorm.DB, o *entity.Order, to entity.OrderStatus, actor string, actorID *string, note string) error {
	now := clock.Now()
	ok, err := u.advance(ctx, tx, o, to, now)
	if err != nil {
		return err
	}
	if !ok {
		return apperror.New(apperror.OrderInvalidTransition, "order changed meanwhile")
	}
	if o.Status.HoldsReservation() {
		if err := u.Stock.Release(ctx, tx, o); err != nil {
			return err
		}
	}
	if err := u.releaseFlash(ctx, tx, o); err != nil {
		return err
	}
	if err := u.Payments.ExpirePending(ctx, tx, o.ID, now); err != nil {
		return err
	}
	if err := u.history(ctx, tx, o.ID, o.Status, to, actor, actorID, note); err != nil {
		return err
	}
	return u.Mail.Order(ctx, tx, entity.EmailOrderCancelled, o, "")
}

// releaseFlash gives back the flash sale quota of an order that will not be
// filled, even after its session ended, so the numbers stay true (RFC 0009 §3).
func (u *Usecase) releaseFlash(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	if !o.HasFlashItems() {
		return nil
	}
	return u.Flash.Release(ctx, tx, o.ID)
}

func (u *Usecase) history(ctx context.Context, tx *gorm.DB, orderID string, from, to entity.OrderStatus, actor string, actorID *string, note string) error {
	h := &entity.OrderStatusHistory{OrderID: orderID, ToStatus: to, Actor: actor, ActorID: actorID, Note: note}
	if from != "" {
		h.FromStatus = &from
	}
	return u.Orders.AddHistory(ctx, tx, h)
}

// sortedItems orders by variant so concurrent orders lock stock rows in the
// same order and cannot deadlock (RFC 0004 §2).
func sortedItems(items []entity.OrderItem) []entity.OrderItem {
	out := append([]entity.OrderItem{}, items...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].VariantID < out[j-1].VariantID; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

var jakarta = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
		return loc
	}
	return time.FixedZone("WIB", 7*3600)
}()

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

// wrap passes business errors through and hides the rest.
func wrap(ctx context.Context, msg string, err error) error {
	if err == nil {
		return nil
	}
	var appErr *apperror.AppError
	if errors.As(err, &appErr) {
		return err
	}
	return internal(ctx, msg, err)
}
