// Package mail stores the email queue and the links sent by email (RFC 0020).
package mail

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.MailRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) conn(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *Repository) SetOrderLocale(ctx context.Context, tx *gorm.DB, orderID, loc string) error {
	return r.conn(ctx, tx).Exec("INSERT INTO order_locales (order_id, locale) VALUES (?, ?)", orderID, loc).Error
}

func (r *Repository) Enqueue(ctx context.Context, tx *gorm.DB, e *entity.Email) error {
	e.ID = utils.NewID()
	return r.conn(ctx, tx).Exec(`
INSERT INTO emails (id, kind, order_id, customer_id, link_id, to_email, locale, detail, next_try_at)
VALUES (@id, @kind, @order, @customer, @link, @to,
        COALESCE(NULLIF(@locale, ''), (SELECT locale FROM order_locales WHERE order_id = @order), @default), @detail, @at)`,
		map[string]any{"id": e.ID, "kind": string(e.Kind), "order": e.OrderID, "customer": e.CustomerID, "link": e.LinkID,
			"to": e.ToEmail, "locale": e.Locale, "default": locale.Default, "detail": e.Detail, "at": e.NextTryAt}).Error
}

func (r *Repository) Claim(ctx context.Context, now, lease time.Time, limit int) ([]entity.Email, error) {
	var out []entity.Email
	err := r.db.WithContext(ctx).Raw(`
UPDATE emails SET attempts = attempts + 1, next_try_at = @lease
WHERE id IN (SELECT id FROM emails WHERE status = 'pending' AND next_try_at <= @now
             ORDER BY next_try_at LIMIT @limit FOR UPDATE SKIP LOCKED)
RETURNING *`, map[string]any{"now": now, "lease": lease, "limit": limit}).Scan(&out).Error
	return out, err
}

func (r *Repository) Finish(ctx context.Context, e *entity.Email) error {
	return r.db.WithContext(ctx).Exec("UPDATE emails SET status = ?, next_try_at = ?, sent_at = ?, error = ? WHERE id = ?",
		string(e.Status), e.NextTryAt, e.SentAt, e.Error, e.ID).Error
}

func (r *Repository) Retry(ctx context.Context, id string, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Exec(
		"UPDATE emails SET status = 'pending', attempts = 0, next_try_at = ? WHERE id = ? AND status = 'failed'", now, id)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) List(ctx context.Context, f entity.EmailFilter) ([]entity.Email, bool, error) {
	q := r.db.WithContext(ctx).Table("emails e").Select("e.*, o.order_no").
		Joins("LEFT JOIN orders o ON o.id = e.order_id")
	if len(f.Statuses) > 0 {
		q = q.Where("e.status IN ?", f.Statuses)
	}
	if f.Query != "" {
		like := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(f.Query) + "%"
		// Two lookups, each by its own index: an OR over both tables reads them whole.
		q = q.Where(`e.id IN (
			SELECT id FROM emails WHERE lower(to_email) LIKE ?
			UNION ALL
			SELECT m.id FROM emails m JOIN orders mo ON mo.id = m.order_id WHERE mo.order_no LIKE ? OR mo.order_no LIKE ?)`,
			strings.ToLower(like), like, strings.ToUpper(like))
	}
	var rows []entity.Email
	// Ids are in time order.
	if err := q.Order("e.id DESC").Limit(f.Limit + 1).Offset((f.Page - 1) * f.Limit).Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	if len(rows) > f.Limit {
		return rows[:f.Limit], true, nil
	}
	return rows, false, nil
}

var _ repository.CustomerLinkRepository = (*Links)(nil)

type Links struct {
	db *gorm.DB
}

func NewLinks(db *gorm.DB) *Links { return &Links{db: db} }

func (r *Links) Create(ctx context.Context, tx *gorm.DB, l *entity.CustomerLink) error {
	l.ID = utils.NewID()
	return tx.WithContext(ctx).Exec("INSERT INTO customer_links (id, customer_id, purpose, email, expires_at) VALUES (?, ?, ?, ?, ?)",
		l.ID, l.CustomerID, string(l.Purpose), l.Email, l.ExpiresAt).Error
}

func (r *Links) Find(ctx context.Context, id string) (*entity.CustomerLink, error) {
	var l entity.CustomerLink
	res := r.db.WithContext(ctx).Raw("SELECT * FROM customer_links WHERE id = ?", id).Scan(&l)
	if res.Error == nil && res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &l, res.Error
}

func (r *Links) Use(ctx context.Context, tx *gorm.DB, id string, now time.Time) (bool, error) {
	res := tx.WithContext(ctx).Exec("UPDATE customer_links SET used_at = ? WHERE id = ? AND used_at IS NULL AND expires_at > ?", now, id, now)
	return res.RowsAffected == 1, res.Error
}

func (r *Links) UseAll(ctx context.Context, tx *gorm.DB, customerID string, purpose entity.LinkPurpose, now time.Time) error {
	return tx.WithContext(ctx).Exec("UPDATE customer_links SET used_at = ? WHERE customer_id = ? AND purpose = ? AND used_at IS NULL",
		now, customerID, string(purpose)).Error
}
