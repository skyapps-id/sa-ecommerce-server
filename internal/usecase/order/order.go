// Package order turns carts into orders and follows them through payment
// (RFC 0004 §4–5). Payment gateways and couriers sit behind ports, so the
// same logic serves the sandbox and any real provider.
package order

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/repository"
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
	Payments repository.PaymentRepository
	Carts    repository.CartRepository
	Stock    repository.StockRepository
	Flash    repository.FlashSaleRepository
	Accounts usecase.AccountUsecase
	Shipping usecase.ShippingUsecase
	Gateway  payment.Gateway
	TM       usecase.TransactionManager
}

type Usecase struct {
	Deps
	cfg Config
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

func (u *Usecase) PaymentProvider() string { return u.Gateway.Name() }

// AccessToken is HMAC(secret, order id): nothing to store, and the same token
// comes back when a lost response is retried.
func (u *Usecase) AccessToken(o *entity.Order) string {
	m := hmac.New(sha256.New, u.cfg.TokenSecret)
	m.Write([]byte("order:" + o.ID))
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
	return u.find(ctx, orderNo, access)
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
	counts, err := u.Orders.CountByTab(ctx, f.CustomerID)
	if err != nil {
		return nil, false, nil, internal(ctx, "failed to count orders", err)
	}
	return out, more, counts, nil
}

func (u *Usecase) Cancel(ctx context.Context, orderNo string, access usecase.OrderAccess) (*entity.Order, error) {
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	actor := entity.ActorCustomer
	var actorID *string
	if access.CustomerID != "" {
		actorID = &access.CustomerID
	}
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if !entity.CanTransition(cur.Status, entity.OrderCancelled, actor) {
			return apperror.New(apperror.OrderInvalidTransition, "this order can no longer be cancelled")
		}
		return u.close(ctx, tx, cur, entity.OrderCancelled, actor, actorID, "")
	})
	if err != nil {
		return nil, wrap(ctx, "failed to cancel order", err)
	}
	return u.Orders.FindByNo(ctx, nil, o.OrderNo)
}

// close ends an unpaid order (EXPIRED or CANCELLED): the reservation goes
// back, pending payment attempts expire. o must be locked.
func (u *Usecase) close(ctx context.Context, tx *gorm.DB, o *entity.Order, to entity.OrderStatus, actor string, actorID *string, note string) error {
	now := clock.Now()
	ok, err := u.Orders.SetStatus(ctx, tx, o.ID, o.Status, to, now)
	if err != nil {
		return err
	}
	if !ok {
		return apperror.New(apperror.OrderInvalidTransition, "order changed meanwhile")
	}
	if o.Status.HoldsReservation() {
		for _, it := range sortedItems(o.Items) {
			if err := u.Stock.Release(ctx, tx, it.VariantID, it.Quantity); err != nil {
				return err
			}
			if err := u.record(ctx, tx, o, it.VariantID, 0, -it.Quantity, entity.StockReasonOrderRelease); err != nil {
				return err
			}
		}
	}
	if err := u.releaseFlash(ctx, tx, o); err != nil {
		return err
	}
	if err := u.Payments.ExpirePending(ctx, tx, o.ID, now); err != nil {
		return err
	}
	return u.history(ctx, tx, o.ID, o.Status, to, actor, actorID, note)
}

// releaseFlash gives back the flash sale quota of an order that will not be
// filled, even after its session ended, so the numbers stay true (RFC 0009 §3).
func (u *Usecase) releaseFlash(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	if !o.HasFlashItems() {
		return nil
	}
	return u.Flash.Release(ctx, tx, o.ID)
}

func (u *Usecase) record(ctx context.Context, tx *gorm.DB, o *entity.Order, variantID string, onHand, reserved int, reason string) error {
	ref := entity.StockRefOrder
	return u.Stock.Record(ctx, tx, &entity.StockMovement{
		VariantID: variantID, DeltaOnHand: onHand, DeltaReserved: reserved, Reason: reason,
		RefType: &ref, RefID: &o.ID, Note: o.OrderNo,
	})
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

// orderNoAlphabet has no 0/O or 1/I/L, so a number read aloud is not misheard.
const orderNoAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

var jakarta = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
		return loc
	}
	return time.FixedZone("WIB", 7*3600)
}()

// newOrderNo is SA-YYMMDD-XXXXX (RFC 0004 §4): the date in WIB and five random characters.
func newOrderNo(now time.Time) (string, error) {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = orderNoAlphabet[int(b[i])%len(orderNoAlphabet)]
	}
	return "SA-" + now.In(jakarta).Format("060102") + "-" + string(b), nil
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg)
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
