package usecase

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// OrderMail queues emails about an order, in the order's transaction (RFC 0020).
type OrderMail interface {
	// Placed tells about the orders of one checkout, and remembers the language
	// for their later emails.
	Placed(ctx context.Context, tx *gorm.DB, orders []*entity.Order, locale string) error
	Order(ctx context.Context, tx *gorm.DB, kind entity.EmailKind, o *entity.Order, detail string) error
}

// AccountMail queues an email with a customer's one-time link.
type AccountMail interface {
	Link(ctx context.Context, tx *gorm.DB, kind entity.EmailKind, l *entity.CustomerLink, locale string) error
}

// MailStatus is how the store sends email.
type MailStatus struct {
	// Provider is "sandbox" when nothing really leaves.
	Provider  string
	FromEmail string
	FromName  string
	ReplyTo   string
}

type MailUsecase interface {
	Status(ctx context.Context) (*MailStatus, error)
	// SendTest sends one right now, and answers MAIL_FAILED with the reason.
	SendTest(ctx context.Context, to, locale string) error
	List(ctx context.Context, f entity.EmailFilter) (rows []entity.Email, hasMore bool, err error)
	// Retry queues a failed email again.
	Retry(ctx context.Context, id string) error
	// Deliver sends what is due; n is how many it handled, 0 when none were.
	Deliver(ctx context.Context) (n int, err error)
}
