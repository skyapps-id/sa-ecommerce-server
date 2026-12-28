package stock

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.StockRepository = (*Repository)(nil)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

func (r *Repository) FindVariant(ctx context.Context, tx *gorm.DB, id string) (*entity.ProductVariant, error) {
	var m model.ProductVariant
	if err := tx.WithContext(ctx).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	v := m.ToEntity()
	return &v, nil
}

// AdjustOnHand is one conditional UPDATE, so concurrent adjustments and
// reservations cannot push stock below what is reserved (RFC 0004 §2).
func (r *Repository) AdjustOnHand(ctx context.Context, tx *gorm.DB, variantID string, delta int) (bool, error) {
	res := tx.WithContext(ctx).
		Model(&model.ProductVariant{}).
		Where("id = ? AND stock_on_hand + ? >= stock_reserved", variantID, delta).
		Updates(map[string]any{
			"stock_on_hand": gorm.Expr("stock_on_hand + ?", delta),
			"updated_at":    clock.Now(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *Repository) Record(ctx context.Context, tx *gorm.DB, m *entity.StockMovement) error {
	m.ID = utils.NewID()
	return tx.WithContext(ctx).Create(model.ToStockMovementModel(m)).Error
}
