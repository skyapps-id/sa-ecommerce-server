package payment

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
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
	sum := decimal.Zero
	parts := make([]model.PaymentOrder, len(p.Parts))
	for i, x := range p.Parts {
		sum = sum.Add(x.Amount)
		parts[i] = model.PaymentOrder{PaymentID: p.ID, OrderID: x.OrderID, Amount: x.Amount}
	}
	if !sum.Equal(p.Amount) {
		return fmt.Errorf("payment %s: its orders add up to %s, not %s", p.InvoiceNo, sum, p.Amount)
	}
	if err := r.conn(tx).WithContext(ctx).Create(&parts).Error; err != nil {
		return err
	}
	if p.Transfer != nil {
		if err := r.conn(tx).WithContext(ctx).Create(model.ToBankTransferModel(p.ID, p.Transfer)).Error; err != nil {
			return err
		}
	}
	if p.Code == "" {
		return nil
	}
	return r.conn(tx).WithContext(ctx).Create(&model.PaymentCode{PaymentID: p.ID, Kind: p.CodeKind, Code: p.Code}).Error
}

// loadParts adds what each order takes of a payment.
func loadParts(db *gorm.DB, p *entity.Payment) error {
	var rows []model.PaymentOrder
	if err := db.Where("payment_id = ?", p.ID).Order("order_id").Find(&rows).Error; err != nil {
		return err
	}
	p.Parts = make([]entity.PaymentPart, len(rows))
	for i, r := range rows {
		p.Parts[i] = entity.PaymentPart{OrderID: r.OrderID, Amount: r.Amount}
	}
	return nil
}

// LoadTransfer fills in the bank transfer of a payment that is one.
func LoadTransfer(db *gorm.DB, p *entity.Payment) error {
	if p.Provider != entity.PaymentTransfer {
		return nil
	}
	var m model.BankTransfer
	if err := db.Where("payment_id = ?", p.ID).Take(&m).Error; err != nil {
		return err
	}
	p.Transfer = m.ToEntity()
	return nil
}

// LoadCode fills in what the store shows to pay with, if the payment has it.
func LoadCode(db *gorm.DB, p *entity.Payment) error {
	var cs []model.PaymentCode
	if err := db.Where("payment_id = ?", p.ID).Limit(1).Find(&cs).Error; err != nil {
		return err
	}
	if len(cs) > 0 {
		p.CodeKind, p.Code = cs[0].Kind, cs[0].Code
	}
	return nil
}

func (r *Repository) InvoiceByCode(ctx context.Context, provider, code string) (string, error) {
	var invoice string
	err := r.db.WithContext(ctx).Raw(`
SELECT p.invoice_no FROM payment_codes c JOIN payments p ON p.id = c.payment_id
WHERE c.code = ? AND p.provider = ?
ORDER BY p.created_at DESC LIMIT 1`, code, provider).Scan(&invoice).Error
	if err == nil && invoice == "" {
		err = gorm.ErrRecordNotFound
	}
	return invoice, err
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
	p := m.ToEntity()
	if err := loadParts(r.conn(tx).WithContext(ctx), p); err != nil {
		return nil, err
	}
	if err := LoadTransfer(r.conn(tx).WithContext(ctx), p); err != nil {
		return nil, err
	}
	if tx != nil {
		// Locked to change its status: the code is not needed.
		return p, nil
	}
	return p, LoadCode(r.db.WithContext(ctx), p)
}

func (r *Repository) CountForCheckout(ctx context.Context, tx *gorm.DB, checkoutID string) (int64, error) {
	var n int64
	err := r.conn(tx).WithContext(ctx).Model(&model.Payment{}).Where("checkout_id = ?", checkoutID).Count(&n).Error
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
		"updated_at":   clock.Now(),
	}).Error
}

func (r *Repository) Unsettled(ctx context.Context, provider string, createdAfter, createdBefore, expiredAfter time.Time, limit int) ([]entity.Payment, error) {
	var ms []model.Payment
	err := r.db.WithContext(ctx).
		Where("status IN ('pending', 'expired') AND provider = ? AND created_at > ? AND created_at < ? AND expires_at > ?",
			provider, createdAfter, createdBefore, expiredAfter).
		Order("created_at DESC").Limit(limit).Find(&ms).Error
	if err != nil {
		return nil, err
	}
	out := make([]entity.Payment, len(ms))
	for i := range ms {
		out[i] = *ms[i].ToEntity()
	}
	return out, nil
}

func (r *Repository) ExpirePending(ctx context.Context, tx *gorm.DB, orderID string, at time.Time) error {
	return tx.WithContext(ctx).Model(&model.Payment{}).
		Where("status = ? AND id IN (SELECT payment_id FROM payment_orders WHERE order_id = ?)", entity.PaymentPending, orderID).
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
