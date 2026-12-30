// Package bankaccount stores the bank accounts customers save for refunds.
package bankaccount

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.BankAccountRepository = (*Repository)(nil)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) List(ctx context.Context, tx *gorm.DB, customerID string) ([]entity.BankAccount, error) {
	db := r.db
	if tx != nil {
		db = tx
	}
	var rows []model.CustomerBankAccount
	if err := db.WithContext(ctx).Where("customer_id = ?", customerID).
		Order("is_default DESC, created_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.BankAccount, len(rows))
	for i := range rows {
		out[i] = *rows[i].ToEntity()
	}
	return out, nil
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, a *entity.BankAccount) error {
	a.ID = utils.NewID()
	m := model.CustomerBankAccount(*a)
	return tx.WithContext(ctx).Create(&m).Error
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, a *entity.BankAccount) error {
	return tx.WithContext(ctx).Model(&model.CustomerBankAccount{}).Where("customer_id = ? AND id = ?", a.CustomerID, a.ID).
		Updates(map[string]any{"bank_code": a.BankCode, "bank_name": a.BankName, "account_number": a.AccountNumber,
			"account_holder": a.AccountHolder, "is_default": a.IsDefault, "updated_at": gorm.Expr("now()")}).Error
}

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, customerID, id string) error {
	return tx.WithContext(ctx).Where("customer_id = ? AND id = ?", customerID, id).Delete(&model.CustomerBankAccount{}).Error
}

func (r *Repository) SetDefault(ctx context.Context, tx *gorm.DB, customerID, id string) error {
	// The unique index allows one default at a time, so the old one goes first.
	if err := r.ClearDefault(ctx, tx, customerID); err != nil {
		return err
	}
	return tx.WithContext(ctx).Model(&model.CustomerBankAccount{}).Where("customer_id = ? AND id = ?", customerID, id).
		Updates(map[string]any{"is_default": true, "updated_at": gorm.Expr("now()")}).Error
}

func (r *Repository) ClearDefault(ctx context.Context, tx *gorm.DB, customerID string) error {
	return tx.WithContext(ctx).Model(&model.CustomerBankAccount{}).Where("customer_id = ? AND is_default", customerID).
		Updates(map[string]any{"is_default": false, "updated_at": gorm.Expr("now()")}).Error
}
