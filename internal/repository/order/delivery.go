package order

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) MarkPaid(ctx context.Context, tx *gorm.DB, id string, at time.Time) error {
	return tx.WithContext(ctx).Model(&model.Order{}).Where("id = ?", id).
		Updates(map[string]any{"paid_at": at, "updated_at": at}).Error
}

func (r *Repository) LeaveTrip(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Exec(`
DELETE FROM delivery_stops s USING delivery_trips t
WHERE t.id = s.trip_id AND s.order_id = ? AND s.status = 'pending' AND t.status = 'assigned'`, id).Error
}

func index(orders []*entity.Order) (ids []string, byID map[string]*entity.Order) {
	byID = make(map[string]*entity.Order, len(orders))
	for _, o := range orders {
		ids = append(ids, o.ID)
		byID[o.ID] = o
	}
	return ids, byID
}

// loadCODs marks the orders paid at the door.
func (r *Repository) loadCODs(db *gorm.DB, orders []*entity.Order) error {
	if len(orders) == 0 {
		return nil
	}
	ids, byID := index(orders)
	var cods []string
	if err := db.Raw("SELECT order_id FROM order_cods WHERE order_id IN ?", ids).Scan(&cods).Error; err != nil {
		return err
	}
	for _, id := range cods {
		byID[id].COD = true
	}
	return nil
}

// loadDeliveries adds each order's latest place on a driver's trip.
func (r *Repository) loadDeliveries(db *gorm.DB, orders []*entity.Order) error {
	if len(orders) == 0 {
		return nil
	}
	ids, byID := index(orders)
	var rows []struct {
		OrderID, TripID, TripNumber, TripStatus, StopID, StopStatus   string
		FailReason, Note, ReceiverName, PhotoURL                      string
		DriverID, DriverName, DriverPhone, DriverVehicle, DriverPlate string
	}
	if err := db.Raw(`
SELECT DISTINCT ON (s.order_id) s.order_id, t.id AS trip_id, t.number AS trip_number, t.status AS trip_status,
       s.id AS stop_id, s.status AS stop_status, s.fail_reason, s.note, s.receiver_name, s.photo_url,
       d.admin_id AS driver_id, a.name AS driver_name, d.phone AS driver_phone, d.vehicle AS driver_vehicle, d.plate_no AS driver_plate
FROM delivery_stops s
JOIN delivery_trips t ON t.id = s.trip_id
JOIN delivery_drivers d ON d.admin_id = t.driver_id
JOIN admins a ON a.id = d.admin_id
WHERE s.order_id IN ? AND t.status <> 'cancelled'
ORDER BY s.order_id, s.id DESC`, ids).Scan(&rows).Error; err != nil {
		return err
	}
	for _, x := range rows {
		byID[x.OrderID].Delivery = &entity.OrderDelivery{TripID: x.TripID, TripNumber: x.TripNumber,
			TripStatus: entity.TripStatus(x.TripStatus), StopID: x.StopID, StopStatus: entity.StopStatus(x.StopStatus),
			FailReason: x.FailReason, Note: x.Note, ReceiverName: x.ReceiverName, PhotoURL: x.PhotoURL,
			Driver: entity.Driver{ID: x.DriverID, Name: x.DriverName, Phone: x.DriverPhone, Vehicle: x.DriverVehicle, PlateNo: x.DriverPlate}}
	}
	return nil
}

func (r *Repository) ForTrips(ctx context.Context, ids []string) (map[string]*entity.Order, error) {
	if len(ids) == 0 {
		return map[string]*entity.Order{}, nil
	}
	db := r.db.WithContext(ctx)
	var rows []model.Order
	if err := db.Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	orders := make([]*entity.Order, len(rows))
	for i := range rows {
		orders[i] = rows[i].ToEntity()
	}
	for _, load := range []func(*gorm.DB, []*entity.Order) error{r.loadItems, r.loadCODs, r.loadCancelRequests, r.loadDeliveries} {
		if err := load(db, orders); err != nil {
			return nil, err
		}
	}
	_, byID := index(orders)
	return byID, nil
}
