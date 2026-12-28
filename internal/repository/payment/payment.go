package payment

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.PaymentRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, p *entity.Payment) error {
	p.ID = utils.NewID()
	m := model.ToPaymentModel(p)
	if err := r.conn(tx).WithContext(ctx).Create(m).Error; err != nil {
		return err
	}
	p.CreatedAt, p.UpdatedAt = m.CreatedAt, m.UpdatedAt
	return nil
}

func (r *Repository) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return r.db
}

func (r *Repository) FindByInvoice(ctx context.Context, tx *gorm.DB, provider, invoiceNo string) (*entity.Payment, error) {
	q := r.conn(tx).WithContext(ctx)
	if tx != nil {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var m model.Payment
	if err := q.Where("provider = ? AND invoice_no = ?", provider, invoiceNo).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) CountForOrder(ctx context.Context, tx *gorm.DB, orderID string) (int64, error) {
	var n int64
	err := r.conn(tx).WithContext(ctx).Model(&model.Payment{}).Where("order_id = ?", orderID).Count(&n).Error
	return n, err
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, p *entity.Payment) error {
	return r.conn(tx).WithContext(ctx).Model(&model.Payment{}).Where("id = ?", p.ID).Updates(map[string]any{
		"provider_ref": p.ProviderRef,
		"method":       p.Method,
		"status":       p.Status,
		"redirect_url": p.RedirectURL,
		"expires_at":   p.ExpiresAt,
		"paid_at":      p.PaidAt,
		"updated_at":   time.Now().UTC(),
	}).Error
}

func (r *Repository) ExpirePending(ctx context.Context, tx *gorm.DB, orderID string, at time.Time) error {
	return tx.WithContext(ctx).Model(&model.Payment{}).
		Where("order_id = ? AND status = ?", orderID, entity.PaymentPending).
		Updates(map[string]any{"status": entity.PaymentExpired, "updated_at": at}).Error
}

func (r *Repository) RecordNotification(ctx context.Context, n *entity.PaymentNotification) error {
	n.ID = utils.NewID()
	m := &model.PaymentNotification{ID: n.ID, Provider: n.Provider, InvoiceNo: n.InvoiceNo,
		Payload: string(n.Payload), SignatureValid: n.SignatureValid, Error: n.Error}
	if err := r.db.WithContext(ctx).Create(m).Error; err != nil {
		return err
	}
	n.CreatedAt = m.CreatedAt
	return nil
}

func (r *Repository) FinishNotification(ctx context.Context, id string, at time.Time, errMsg string) error {
	return r.db.WithContext(ctx).Model(&model.PaymentNotification{}).Where("id = ?", id).
		Updates(map[string]any{"processed_at": at, "error": errMsg}).Error
}
