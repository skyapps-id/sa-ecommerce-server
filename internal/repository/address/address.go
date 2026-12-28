package address

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.AddressRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) List(ctx context.Context, customerID string) ([]entity.Address, error) {
	var rows []model.Address
	if err := r.db.WithContext(ctx).
		Where("customer_id = ?", customerID).
		Order("is_default DESC, created_at DESC, id DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.Address, len(rows))
	for i := range rows {
		out[i] = *rows[i].ToEntity()
	}
	return out, nil
}

func (r *Repository) Find(ctx context.Context, tx *gorm.DB, customerID, id string) (*entity.Address, error) {
	var m model.Address
	if err := tx.WithContext(ctx).
		Where("customer_id = ? AND id = ?", customerID, id).
		Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) Count(ctx context.Context, tx *gorm.DB, customerID string) (int64, error) {
	var n int64
	err := tx.WithContext(ctx).Model(&model.Address{}).
		Where("customer_id = ?", customerID).
		Count(&n).Error
	return n, err
}

func (r *Repository) Newest(ctx context.Context, tx *gorm.DB, customerID, exceptID string) (*entity.Address, error) {
	var m model.Address
	if err := tx.WithContext(ctx).
		Where("customer_id = ? AND id <> ?", customerID, exceptID).
		Order("created_at DESC, id DESC").
		Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, a *entity.Address) error {
	a.ID = utils.NewID()
	return tx.WithContext(ctx).Create(model.ToAddressModel(a)).Error
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, a *entity.Address) error {
	return tx.WithContext(ctx).Model(&model.Address{}).
		Where("customer_id = ? AND id = ?", a.CustomerID, a.ID).
		Updates(map[string]any{
			"label":          a.Label,
			"recipient_name": a.RecipientName,
			"phone":          a.Phone,
			"address_line":   a.AddressLine,
			"district":       a.District,
			"city":           a.City,
			"province":       a.Province,
			"village":        a.Village,
			"region_code":    a.RegionCode,
			"postal_code":    a.PostalCode,
			"latitude":       a.Latitude,
			"longitude":      a.Longitude,
			"note":           a.Note,
			"is_default":     a.IsDefault,
			"updated_at":     gorm.Expr("now()"),
		}).Error
}

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, customerID, id string) error {
	return tx.WithContext(ctx).
		Where("customer_id = ? AND id = ?", customerID, id).
		Delete(&model.Address{}).Error
}

func (r *Repository) ClearDefault(ctx context.Context, tx *gorm.DB, customerID string) error {
	return tx.WithContext(ctx).Model(&model.Address{}).
		Where("customer_id = ? AND is_default", customerID).
		Updates(map[string]any{"is_default": false, "updated_at": gorm.Expr("now()")}).Error
}

func (r *Repository) SetDefault(ctx context.Context, tx *gorm.DB, customerID, id string) error {
	return tx.WithContext(ctx).Model(&model.Address{}).
		Where("customer_id = ? AND id = ?", customerID, id).
		Updates(map[string]any{"is_default": true, "updated_at": gorm.Expr("now()")}).Error
}
