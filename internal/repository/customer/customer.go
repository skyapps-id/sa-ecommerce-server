package customer

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.CustomerRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) conn(ctx context.Context, tx []*gorm.DB) *gorm.DB {
	if len(tx) > 0 && tx[0] != nil {
		return tx[0].WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *Repository) FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Customer, error) {
	var m model.Customer
	if err := r.conn(ctx, tx).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) FindByEmail(ctx context.Context, email string) (*entity.Customer, error) {
	var m model.Customer
	if err := r.db.WithContext(ctx).Where("email = ?", email).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) LockForUpdate(ctx context.Context, tx *gorm.DB, id string) error {
	var found string
	return tx.WithContext(ctx).Raw("SELECT id FROM customers WHERE id = ? FOR UPDATE", id).
		Scan(&found).Error
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, c *entity.Customer) error {
	c.ID = utils.NewID()
	return tx.WithContext(ctx).Create(model.ToCustomerModel(c)).Error
}

func (r *Repository) UpdateProfile(ctx context.Context, c *entity.Customer) error {
	return r.db.WithContext(ctx).Model(&model.Customer{}).
		Where("id = ?", c.ID).
		Updates(map[string]any{"name": c.Name, "phone": c.Phone, "updated_at": gorm.Expr("now()")}).Error
}

func (r *Repository) UpdatePassword(ctx context.Context, tx *gorm.DB, id, hash string) error {
	return tx.WithContext(ctx).Model(&model.Customer{}).
		Where("id = ?", id).
		Updates(map[string]any{"password_hash": hash, "updated_at": gorm.Expr("now()")}).Error
}

func (r *Repository) SetEmailVerified(ctx context.Context, tx *gorm.DB, id, email string, at time.Time) error {
	return tx.WithContext(ctx).Model(&model.Customer{}).
		Where("id = ? AND email = ? AND email_verified_at IS NULL", id, email).
		Updates(map[string]any{"email_verified_at": at, "updated_at": gorm.Expr("now()")}).Error
}

func (r *Repository) TouchLogin(ctx context.Context, id string, at time.Time) error {
	return r.db.WithContext(ctx).Model(&model.Customer{}).
		Where("id = ?", id).
		UpdateColumn("last_login_at", at).Error
}
