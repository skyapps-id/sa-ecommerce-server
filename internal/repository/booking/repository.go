// Package booking stores the couriers asked for through the shipping provider.
package booking

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.BookingRepository = (*Repository)(nil)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, b *entity.ShipmentBooking) error {
	b.ID = utils.NewID()
	b.CreatedAt = clock.Now()
	b.UpdatedAt = b.CreatedAt
	return tx.WithContext(ctx).Create(&model.ShipmentBooking{ID: b.ID, OrderID: b.OrderID, Provider: b.Provider,
		Reference: b.Reference, Status: b.Status, CreatedBy: b.CreatedBy, CheckedAt: b.CreatedAt,
		CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt}).Error
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, b *entity.ShipmentBooking) error {
	return tx.WithContext(ctx).Model(&model.ShipmentBooking{}).Where("id = ?", b.ID).Updates(map[string]any{
		"provider_ref": b.ProviderRef, "status": b.Status, "tracking_no": b.TrackingNo, "price": b.Price,
		"pickup_at": b.PickupAt, "track_url": b.TrackURL, "error": b.Error, "updated_at": clock.Now()}).Error
}

func (r *Repository) CountForOrder(ctx context.Context, tx *gorm.DB, orderID string) (int64, error) {
	var n int64
	err := tx.WithContext(ctx).Model(&model.ShipmentBooking{}).Where("order_id = ?", orderID).Count(&n).Error
	return n, err
}

func (r *Repository) Find(ctx context.Context, provider, ref, reference, trackingNo string) (*entity.ShipmentBooking, error) {
	for _, k := range []struct{ column, value string }{{"provider_ref", ref}, {"reference", reference}, {"tracking_no", trackingNo}} {
		if k.value == "" {
			continue
		}
		var m []model.ShipmentBooking
		err := r.db.WithContext(ctx).Where("provider = ? AND "+k.column+" = ?", provider, k.value).
			Order("created_at DESC").Limit(1).Find(&m).Error
		if err != nil {
			return nil, err
		}
		if len(m) > 0 {
			return m[0].ToEntity(), nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *Repository) ClaimOpen(ctx context.Context, provider string, checkedBefore, createdAfter time.Time, limit int) ([]entity.ShipmentBooking, error) {
	var ms []model.ShipmentBooking
	err := r.db.WithContext(ctx).Raw(`
UPDATE shipment_bookings SET checked_at = ? WHERE id IN (
    SELECT id FROM shipment_bookings
    WHERE status IN ('booked', 'picked_up') AND checked_at < ? AND created_at > ? AND provider = ?
    ORDER BY checked_at LIMIT ? FOR UPDATE SKIP LOCKED)
RETURNING *`, clock.Now(), checkedBefore, createdAfter, provider, limit).Scan(&ms).Error
	if err != nil {
		return nil, err
	}
	out := make([]entity.ShipmentBooking, len(ms))
	for i := range ms {
		out[i] = *ms[i].ToEntity()
	}
	return out, nil
}
