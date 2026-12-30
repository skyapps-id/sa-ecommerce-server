// Package mail writes and sends the store's emails (RFC 0020). What happened
// queues an email in its own transaction; a worker makes the text from the
// data as it is by then, and sends it.
package mail

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

// placedDelay lets checkout get the payment code first, so the email has it.
const placedDelay = 10 * time.Second

var (
	_ usecase.OrderMail   = (*Queue)(nil)
	_ usecase.AccountMail = (*Queue)(nil)
)

type Queue struct {
	repo repository.MailRepository
}

func NewQueue(repo repository.MailRepository) *Queue { return &Queue{repo: repo} }

func (q *Queue) Placed(ctx context.Context, tx *gorm.DB, o *entity.Order, loc string) error {
	loc = locale.Parse(loc)
	if loc != locale.Default {
		if err := q.repo.SetOrderLocale(ctx, tx, o.ID, loc); err != nil {
			return err
		}
	}
	// A free order is paid at once: that email says enough.
	if o.Total.IsZero() {
		return nil
	}
	return q.repo.Enqueue(ctx, tx, &entity.Email{Kind: entity.EmailOrderPlaced, OrderID: &o.ID, ToEmail: o.Email,
		Locale: loc, NextTryAt: clock.Now().Add(placedDelay)})
}

func (q *Queue) Order(ctx context.Context, tx *gorm.DB, kind entity.EmailKind, o *entity.Order, detail string) error {
	return q.repo.Enqueue(ctx, tx, &entity.Email{Kind: kind, OrderID: &o.ID, ToEmail: o.Email, Detail: detail,
		NextTryAt: clock.Now()})
}

func (q *Queue) Link(ctx context.Context, tx *gorm.DB, kind entity.EmailKind, l *entity.CustomerLink, loc string) error {
	return q.repo.Enqueue(ctx, tx, &entity.Email{Kind: kind, CustomerID: &l.CustomerID, LinkID: &l.ID, ToEmail: l.Email,
		Locale: locale.Parse(loc), NextTryAt: clock.Now()})
}
