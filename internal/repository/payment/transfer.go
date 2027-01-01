package payment

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) TakenTransfers(ctx context.Context, tx *gorm.DB, accountID string, from, to decimal.Decimal, since time.Time) (map[string]bool, error) {
	db := tx.WithContext(ctx)
	// One at a time per account, so two checkouts cannot pick the same amount.
	if err := db.Exec("SELECT pg_advisory_xact_lock(hashtextextended('bank_transfer:' || CAST(? AS text), 0))", accountID).Error; err != nil {
		return nil, err
	}
	var amounts []decimal.Decimal
	if err := db.Raw(`
SELECT t.amount FROM bank_transfers t JOIN payments p ON p.id = t.payment_id
WHERE t.cash_account_id = ? AND t.amount BETWEEN ? AND ? AND (p.status = 'pending' OR p.updated_at > ?)`,
		accountID, from, to, since).Scan(&amounts).Error; err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(amounts))
	for _, a := range amounts {
		out[a.StringFixed(0)] = true
	}
	return out, nil
}

func (r *Repository) SaveTransfer(ctx context.Context, tx *gorm.DB, p *entity.Payment) error {
	db, t := tx.WithContext(ctx), p.Transfer
	if err := db.Model(&model.Payment{}).Where("id = ?", p.ID).
		Updates(map[string]any{"amount": p.Amount, "expires_at": p.ExpiresAt, "updated_at": clock.Now()}).Error; err != nil {
		return err
	}
	for _, x := range p.Parts {
		if err := db.Model(&model.PaymentOrder{}).Where("payment_id = ? AND order_id = ?", p.ID, x.OrderID).
			Update("amount", x.Amount).Error; err != nil {
			return err
		}
	}
	return db.Model(&model.BankTransfer{}).Where("payment_id = ?", p.ID).Updates(map[string]any{
		"status": t.Status, "sender_name": t.SenderName, "submitted_at": t.SubmittedAt, "reject_reason": t.RejectReason,
		"received_amount": t.ReceivedAmount, "decided_by": t.DecidedBy, "decided_at": t.DecidedAt}).Error
}

func (r *Repository) SaveTransferProof(ctx context.Context, tx *gorm.DB, paymentID, contentType string, image []byte) error {
	return tx.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "payment_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"content_type", "image", "created_at"}),
	}).Create(&model.TransferProof{PaymentID: paymentID, ContentType: contentType, Image: image, CreatedAt: clock.Now()}).Error
}

func (r *Repository) TransferProof(ctx context.Context, paymentID string) (contentType string, image []byte, err error) {
	var m model.TransferProof
	err = r.db.WithContext(ctx).Where("payment_id = ?", paymentID).Take(&m).Error
	return m.ContentType, m.Image, err
}
