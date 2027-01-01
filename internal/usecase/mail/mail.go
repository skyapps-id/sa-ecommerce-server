package mail

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/mail"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

const (
	// batch is how many emails one Deliver takes. Sent one by one with a
	// timeout of 15 seconds each, they finish well within the lease.
	batch = 20
	lease = 10 * time.Minute

	maxErrorLen = 300
)

// retryAfter is the wait after each failed attempt; then the email has failed.
var retryAfter = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour}

// Orders is what the emails need from the order flow.
type Orders interface {
	AccessToken(o *entity.Order) string
	PaymentOptions(ctx context.Context) payment.Options
}

type Config struct {
	FromEmail string
	FrontURL  string
	// TokenSecret signs the links to accounts.
	TokenSecret []byte
}

type Deps struct {
	Repo      repository.MailRepository
	Links     repository.CustomerLinkRepository
	Customers repository.CustomerRepository
	OrderRepo repository.OrderRepository
	Orders    Orders
	Store     usecase.StoreUsecase
	Sender    mail.Sender
}

var _ usecase.MailUsecase = (*Usecase)(nil)

type Usecase struct {
	Deps
	cfg Config
}

func NewUsecase(d Deps, cfg Config) *Usecase {
	cfg.FrontURL = strings.TrimRight(cfg.FrontURL, "/")
	return &Usecase{Deps: d, cfg: cfg}
}

func (u *Usecase) Status(ctx context.Context) (*usecase.MailStatus, error) {
	p, err := u.Store.Profile(ctx)
	if err != nil {
		return nil, err
	}
	return &usecase.MailStatus{Provider: u.Sender.Name(), FromEmail: u.cfg.FromEmail, FromName: p.Name, ReplyTo: p.Email}, nil
}

func (u *Usecase) SendTest(ctx context.Context, to, loc string) error {
	email, ok := contact.NormalizeEmail(to)
	if !ok {
		return invalid("to", "must be an email address")
	}
	p, err := u.Store.Profile(ctx)
	if err != nil {
		return err
	}
	m, err := u.message(p, testView(lang(locale.Parse(loc))))
	if err != nil {
		return internal(ctx, "failed to write email", err)
	}
	m.ID, m.To = utils.NewID(), email
	if err := u.Sender.Send(ctx, *m); err != nil {
		return apperror.New(apperror.MailFailed, "the email was not sent").WithDetails(map[string]string{"reason": short(err.Error())})
	}
	return nil
}

func (u *Usecase) List(ctx context.Context, f entity.EmailFilter) ([]entity.Email, bool, error) {
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, false, invalid("status", "pending, sent, failed or skipped")
		}
	}
	f.Page = max(f.Page, 1)
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 20
	}
	f.Query = strings.TrimSpace(f.Query)
	if r := []rune(f.Query); len(r) > 100 {
		f.Query = string(r[:100])
	}
	rows, more, err := u.Repo.List(ctx, f)
	if err != nil {
		return nil, false, internal(ctx, "failed to list emails", err)
	}
	return rows, more, nil
}

func (u *Usecase) Retry(ctx context.Context, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return invalid("id", "must be an id")
	}
	ok, err := u.Repo.Retry(ctx, id, clock.Now())
	if err != nil {
		return internal(ctx, "failed to queue email", err)
	}
	if !ok {
		return apperror.New(apperror.EmailNotFailed, "only a failed email can be sent again")
	}
	return nil
}

func (u *Usecase) Deliver(ctx context.Context) (int, error) {
	now := clock.Now()
	list, err := u.Repo.Claim(ctx, now, now.Add(lease), batch)
	if err != nil {
		return 0, internal(ctx, "failed to take emails", err)
	}
	for i := range list {
		if ctx.Err() != nil {
			// Shutting down: the rest is due again when the lease ends.
			return i, nil
		}
		e := &list[i]
		u.deliver(ctx, e)
		// The email may be out already: its result is saved even while stopping.
		if err := u.Repo.Finish(context.WithoutCancel(ctx), e); err != nil {
			return i, internal(ctx, "failed to save email", err)
		}
	}
	return len(list), nil
}

// deliver makes one attempt and writes on e how it went.
func (u *Usecase) deliver(ctx context.Context, e *entity.Email) {
	m, skip, err := u.compose(ctx, e)
	if err == nil && skip != "" {
		e.Status, e.Error = entity.EmailSkipped, skip
		return
	}
	if err == nil {
		m.ID, m.To = e.ID, e.ToEmail
		err = u.Sender.Send(ctx, *m)
	}
	now := clock.Now()
	switch {
	case err == nil:
		e.Status, e.SentAt, e.Error = entity.EmailSent, &now, ""
		return
	case errors.Is(err, mail.ErrRejected) || e.Attempts > len(retryAfter):
		e.Status = entity.EmailFailed
	default:
		e.NextTryAt = now.Add(retryAfter[e.Attempts-1])
	}
	e.Error = short(err.Error())
	logger.WarnCtx(ctx, "email not sent", "email", e.ID, "kind", string(e.Kind), "attempt", e.Attempts, "status", string(e.Status), "error", err)
}

// compose writes the email from the data as it is now. skip says why it
// should not be sent any more.
func (u *Usecase) compose(ctx context.Context, e *entity.Email) (m *mail.Message, skip string, err error) {
	p, err := u.Store.Profile(ctx)
	if err != nil {
		return nil, "", err
	}
	l := lang(locale.Parse(e.Locale))
	var v *view
	switch {
	case e.LinkID != nil:
		v, skip, err = u.linkView(ctx, e, l)
	case e.OrderID != nil:
		v, skip, err = u.orderView(ctx, e, l)
	default:
		skip = "about nothing"
	}
	if err != nil || skip != "" {
		return nil, skip, err
	}
	m, err = u.message(p, v)
	return m, "", err
}

func (u *Usecase) linkView(ctx context.Context, e *entity.Email, l lang) (*view, string, error) {
	link, err := u.Links.Find(ctx, *e.LinkID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "the link is gone", nil
	}
	if err != nil {
		return nil, "", err
	}
	if link.UsedAt != nil || !clock.Now().Before(link.ExpiresAt) {
		return nil, "the link is used or expired", nil
	}
	c, err := u.Customers.FindByID(ctx, link.CustomerID)
	if err != nil {
		return nil, "", err
	}
	path := "/verify-email"
	if link.Purpose == entity.LinkResetPassword {
		path = "/reset-password"
	}
	return linkView(l, link, c, u.url(l, path)+"?token="+Token(u.cfg.TokenSecret, link)), "", nil
}

func (u *Usecase) orderView(ctx context.Context, e *entity.Email, l lang) (*view, string, error) {
	head, err := u.OrderRepo.Head(ctx, *e.OrderID)
	if err != nil {
		return nil, "", err
	}
	o, err := u.OrderRepo.FindByNo(ctx, nil, head.OrderNo)
	if err != nil {
		return nil, "", err
	}
	stale := false
	switch e.Kind {
	case entity.EmailOrderPlaced:
		stale = o.Status != entity.OrderPendingPayment && !o.Owes() || o.Status == entity.OrderCancelled
	case entity.EmailOrderCancelled:
		// Paid after all, at the last moment.
		stale = o.Status != entity.OrderCancelled && o.Status != entity.OrderExpired
	case entity.EmailTransferRejected:
		stale = o.Status != entity.OrderPendingPayment
	case entity.EmailRefundDue:
		stale = !o.NeedsRefund
	}
	if stale {
		return nil, "the order moved on", nil
	}
	numbers := o.OrderNo
	if e.Kind == entity.EmailOrderPlaced && !o.COD {
		// One payment pays for every parcel, so the email shows them all.
		for _, s := range o.Siblings {
			x, err := u.OrderRepo.FindByNo(ctx, nil, s.OrderNo)
			if err != nil {
				return nil, "", err
			}
			numbers += ", " + x.OrderNo
			o.Items = append(o.Items, x.Items...)
			o.Subtotal, o.ShippingCost = o.Subtotal.Add(x.Subtotal), o.ShippingCost.Add(x.ShippingCost)
			o.Discount, o.Total = o.Discount.Add(x.Discount), o.Total.Add(x.Total)
			o.UniqueCode = o.UniqueCode.Add(x.UniqueCode)
			if !x.IsPickup() {
				o.CourierCode = x.CourierCode
			}
		}
	}
	method := ""
	if p := o.Payment; p != nil && p.Method != nil {
		if m, ok := u.Orders.PaymentOptions(ctx).Find(*p.Method); ok {
			method = m.Name
		}
		if p.Transfer != nil {
			method = "Transfer " + p.Transfer.BankName
		}
	}
	v := orderView(l, e, o, numbers, method, u.url(l, "/orders/"+o.OrderNo)+"?token="+u.Orders.AccessToken(o))
	if v == nil {
		return nil, "unknown kind", nil
	}
	return v, "", nil
}

// url is a page of the store in a language.
func (u *Usecase) url(l lang, path string) string {
	if l != locale.Default {
		return u.cfg.FrontURL + "/" + string(l) + path
	}
	return u.cfg.FrontURL + path
}

func (u *Usecase) message(p *entity.StoreProfile, v *view) (*mail.Message, error) {
	v.dress(p, u.cfg.FrontURL)
	html, err := v.html()
	if err != nil {
		return nil, err
	}
	return &mail.Message{From: mail.Address{Email: u.cfg.FromEmail, Name: v.Store}, ReplyTo: p.Email,
		Subject: v.Subject, HTML: html, Text: v.text()}, nil
}

func short(s string) string {
	if utf8.RuneCountInString(s) > maxErrorLen {
		return string([]rune(s)[:maxErrorLen])
	}
	return s
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
