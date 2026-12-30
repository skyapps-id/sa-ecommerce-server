package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// MailRepository is the email queue (RFC 0020).
type MailRepository interface {
	SetOrderLocale(ctx context.Context, tx *gorm.DB, orderID, locale string) error
	// Enqueue assigns e.ID; an empty locale takes the order's.
	Enqueue(ctx context.Context, tx *gorm.DB, e *entity.Email) error
	// Claim takes up to limit emails due at now and hides them until lease, so
	// no other worker sends them and a crashed one does not lose them.
	Claim(ctx context.Context, now, lease time.Time, limit int) ([]entity.Email, error)
	// Finish saves how an attempt ended.
	Finish(ctx context.Context, e *entity.Email) error
	// Retry queues a failed email again; ok is false when it has not failed.
	Retry(ctx context.Context, id string, now time.Time) (ok bool, err error)
	// List is newest first; hasMore tells if a next page exists.
	List(ctx context.Context, f entity.EmailFilter) (rows []entity.Email, hasMore bool, err error)
}

// CustomerLinkRepository keeps the one-time links sent by email.
type CustomerLinkRepository interface {
	// Create assigns l.ID.
	Create(ctx context.Context, tx *gorm.DB, l *entity.CustomerLink) error
	Find(ctx context.Context, id string) (*entity.CustomerLink, error)
	// Use spends an open link; ok is false when it was used or has expired.
	Use(ctx context.Context, tx *gorm.DB, id string, now time.Time) (ok bool, err error)
	// UseAll spends every open link of the customer for a purpose.
	UseAll(ctx context.Context, tx *gorm.DB, customerID string, purpose entity.LinkPurpose, now time.Time) error
}
