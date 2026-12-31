// Package delivery stores the store's drivers and their trips (RFC 0023).
package delivery

import (
	"context"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.DeliveryRepository = (*Repository)(nil)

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

// one is ErrRecordNotFound when q has no row.
func one[T any](q *gorm.DB) (*T, error) {
	var rows []T
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &rows[0], nil
}

// --- Drivers ----------------------------------------------------------------

// A driver whose account is off cannot sign in, so is not active either.
const drivers = `
SELECT d.admin_id AS id, a.name, a.email, d.phone, d.vehicle, d.plate_no, d.is_active AND a.is_active AS is_active,
       d.branch_id, b.name AS branch_name,
       (SELECT count(*) FROM delivery_trips t WHERE t.driver_id = d.admin_id AND t.status IN ('assigned', 'on_road')) AS open_trips
FROM delivery_drivers d JOIN admins a ON a.id = d.admin_id JOIN branches b ON b.id = d.branch_id`

func (r *Repository) Drivers(ctx context.Context) ([]entity.Driver, error) {
	out := []entity.Driver{}
	err := r.db.WithContext(ctx).Raw(drivers + " WHERE " + branch.Cond(ctx, "d.branch_id") + " ORDER BY 7 DESC, lower(a.name), a.id").Scan(&out).Error
	return out, err
}

func (r *Repository) Driver(ctx context.Context, tx *gorm.DB, id string) (*entity.Driver, error) {
	return one[entity.Driver](r.conn(ctx, tx).Raw(drivers+" WHERE d.admin_id = ? AND "+branch.OwnedCond(ctx, "d.branch_id"), id))
}

func (r *Repository) Candidates(ctx context.Context) ([]entity.Driver, error) {
	out := []entity.Driver{}
	err := r.db.WithContext(ctx).Raw(`
SELECT a.id, a.name, a.email FROM admins a JOIN admin_roles ar ON ar.admin_id = a.id JOIN roles r ON r.id = ar.role_id
WHERE a.is_active AND (r.code = ? OR r.permissions @> jsonb_build_array(CAST(? AS text)))
  AND NOT EXISTS (SELECT 1 FROM delivery_drivers d WHERE d.admin_id = a.id)
  AND EXISTS (SELECT 1 FROM admin_branches ab WHERE ab.admin_id = a.id AND `+branch.OrCompany(branch.Cond(ctx, "ab.branch_id"), "ab.branch_id")+`)
ORDER BY lower(a.name), a.id LIMIT 200`, entity.RoleOwner, entity.PermDeliveryDrive).Scan(&out).Error
	return out, err
}

func (r *Repository) CreateDriver(ctx context.Context, d *entity.Driver) error {
	return r.db.WithContext(ctx).Exec(`
INSERT INTO delivery_drivers (admin_id, branch_id, phone, vehicle, plate_no, is_active) VALUES (?, ?, ?, ?, ?, ?)`,
		d.ID, d.BranchID, d.Phone, d.Vehicle, d.PlateNo, d.IsActive).Error
}

func (r *Repository) UpdateDriver(ctx context.Context, d *entity.Driver) error {
	return r.db.WithContext(ctx).Exec(`
UPDATE delivery_drivers SET branch_id = ?, phone = ?, vehicle = ?, plate_no = ?, is_active = ?, updated_at = now() WHERE admin_id = ?`,
		d.BranchID, d.Phone, d.Vehicle, d.PlateNo, d.IsActive, d.ID).Error
}

// --- Orders -----------------------------------------------------------------

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

func (r *Repository) ReadyOrderIDs(ctx context.Context, query string, limit int) ([]string, bool, error) {
	q, args := "", []any{}
	if query != "" {
		like := "%" + escapeLike(query) + "%"
		q = " AND (o.order_no ILIKE ? OR o.contact_name ILIKE ? OR o.shipping_address->>'recipient_name' ILIKE ? OR o.shipping_address->>'district' ILIKE ?)"
		args = append(args, like, like, like, like)
	}
	var ids []string
	err := r.db.WithContext(ctx).Raw(`
SELECT o.id FROM orders o
WHERE o.courier_code = 'store' AND o.status IN ('PROCESSING', 'SHIPPED') AND `+branch.Cond(ctx, "o.branch_id")+`
  AND NOT EXISTS (SELECT 1 FROM delivery_stops s JOIN delivery_trips t ON t.id = s.trip_id
                  WHERE s.order_id = o.id AND t.status IN ('assigned', 'on_road'))
  AND NOT EXISTS (SELECT 1 FROM order_cancel_requests c WHERE c.order_id = o.id AND c.status = 'pending')`+q+`
ORDER BY o.created_at, o.id LIMIT ?`, append(args, limit+1)...).Scan(&ids).Error
	if err != nil {
		return nil, false, err
	}
	if len(ids) > limit {
		return ids[:limit], true, nil
	}
	return ids, false, nil
}

func (r *Repository) OrderIDs(ctx context.Context, tx *gorm.DB, orderNos []string) (map[string]string, error) {
	out := map[string]string{}
	if len(orderNos) == 0 {
		return out, nil
	}
	var rows []struct{ ID, OrderNo string }
	if err := r.conn(ctx, tx).Raw("SELECT id, order_no FROM orders WHERE order_no IN ? AND "+branch.OwnedCond(ctx, "branch_id"), orderNos).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, x := range rows {
		out[x.OrderNo] = x.ID
	}
	return out, nil
}

// --- Trips ------------------------------------------------------------------

type tripRow struct {
	ID, Number, Notes, BranchID, BranchName                         string
	Status                                                          entity.TripStatus
	CreatedAt                                                       time.Time
	StartedAt, FinishedAt                                           *time.Time
	DriverID, DriverName, DriverPhone, DriverVehicle, DriverPlateNo string
	DriverActive                                                    bool
	StopCount, DeliveredCount, FailedCount                          int
	CashCollected, CashHeld                                         decimal.Decimal
}

func (t *tripRow) toEntity() entity.DeliveryTrip {
	return entity.DeliveryTrip{ID: t.ID, Number: t.Number, Status: t.Status, BranchID: t.BranchID, BranchName: t.BranchName, Notes: t.Notes, CreatedAt: t.CreatedAt,
		StartedAt: t.StartedAt, FinishedAt: t.FinishedAt, StopCount: t.StopCount, DeliveredCount: t.DeliveredCount, FailedCount: t.FailedCount,
		Driver: entity.Driver{ID: t.DriverID, Name: t.DriverName, Phone: t.DriverPhone, Vehicle: t.DriverVehicle,
			PlateNo: t.DriverPlateNo, IsActive: t.DriverActive, BranchID: t.BranchID, BranchName: t.BranchName},
		Cash: entity.TripCash{Collected: t.CashCollected, Held: t.CashHeld}}
}

// cashOf are the cash payments collected on trip t: an order arrives on one trip only.
const cashOf = `
FROM delivery_stops s JOIN payment_orders x ON x.order_id = s.order_id JOIN payments p ON p.id = x.payment_id
WHERE s.trip_id = t.id AND s.status = 'delivered' AND p.provider = '` + entity.PaymentCOD + `' AND p.status = 'paid'`

const held = " AND p.requires_clearing AND p.clearing_settlement_id IS NULL"

const trips = `
SELECT t.id, t.number, t.status, t.notes, t.created_at, t.started_at, t.finished_at, t.driver_id, t.branch_id, b.name AS branch_name,
       a.name AS driver_name, d.phone AS driver_phone, d.vehicle AS driver_vehicle, d.plate_no AS driver_plate_no,
       d.is_active AND a.is_active AS driver_active, n.*, c.*
FROM delivery_trips t
JOIN delivery_drivers d ON d.admin_id = t.driver_id
JOIN admins a ON a.id = t.driver_id
JOIN branches b ON b.id = t.branch_id
CROSS JOIN LATERAL (SELECT count(*) AS stop_count, count(*) FILTER (WHERE status = 'delivered') AS delivered_count,
    count(*) FILTER (WHERE status = 'failed') AS failed_count FROM delivery_stops WHERE trip_id = t.id) n
CROSS JOIN LATERAL (SELECT COALESCE(sum(p.amount), 0) AS cash_collected,
    COALESCE(sum(p.amount) FILTER (WHERE true` + held + `), 0) AS cash_held ` + cashOf + `) c`

func (r *Repository) ListTrips(ctx context.Context, f entity.TripFilter) ([]entity.DeliveryTrip, bool, error) {
	q, args := trips+" WHERE "+branch.Cond(ctx, "t.branch_id"), []any{}
	if len(f.Statuses) > 0 {
		q, args = q+" AND t.status IN ?", append(args, f.Statuses)
	}
	if f.DriverID != "" {
		q, args = q+" AND t.driver_id = ?", append(args, f.DriverID)
	}
	if f.CashHeld {
		// From the few payments still waiting, not from every trip.
		q += ` AND t.id IN (SELECT s.trip_id FROM payments p JOIN payment_orders x ON x.payment_id = p.id
			JOIN delivery_stops s ON s.order_id = x.order_id AND s.status = 'delivered'
			WHERE p.provider = '` + entity.PaymentCOD + `' AND p.status = 'paid'` + held + ")"
	}
	if f.Query != "" {
		like := "%" + escapeLike(f.Query) + "%"
		q += ` AND (t.number ILIKE ? OR EXISTS (SELECT 1 FROM delivery_stops s JOIN orders o ON o.id = s.order_id
			WHERE s.trip_id = t.id AND o.order_no ILIKE ?))`
		args = append(args, like, like)
	}
	var rows []tripRow
	err := r.db.WithContext(ctx).Raw(q+" ORDER BY t.id DESC LIMIT ? OFFSET ?", append(args, f.Limit+1, (f.Page-1)*f.Limit)...).Scan(&rows).Error
	if err != nil {
		return nil, false, err
	}
	more := len(rows) > f.Limit
	if more {
		rows = rows[:f.Limit]
	}
	out := make([]entity.DeliveryTrip, len(rows))
	for i := range rows {
		out[i] = rows[i].toEntity()
	}
	return out, more, nil
}

func (r *Repository) DriverSummary(ctx context.Context, driverID string, from time.Time) (*entity.DriverSummary, error) {
	db := r.db.WithContext(ctx)
	var now struct {
		Remaining           int
		ToCollect, CashHeld decimal.Decimal
		Branch              string
	}
	err := db.Raw(`
SELECT w.remaining, w.to_collect, c.cash_held,
       COALESCE((SELECT b.name FROM delivery_drivers d JOIN branches b ON b.id = d.branch_id
                 WHERE d.admin_id = ? AND (SELECT count(*) FROM branches) > 1), '') AS branch
FROM (SELECT count(*) AS remaining, COALESCE(sum(o.total) FILTER (WHERE o.paid_at IS NULL AND k.order_id IS NOT NULL), 0) AS to_collect
      FROM delivery_trips t JOIN delivery_stops s ON s.trip_id = t.id JOIN orders o ON o.id = s.order_id
      LEFT JOIN order_cods k ON k.order_id = o.id
      WHERE t.driver_id = ? AND t.status IN ('assigned', 'on_road') AND s.status IN ('pending', 'heading')) w
CROSS JOIN (SELECT COALESCE(sum(p.amount), 0) AS cash_held
      FROM payments p JOIN payment_orders x ON x.payment_id = p.id JOIN delivery_stops s ON s.order_id = x.order_id AND s.status = 'delivered' JOIN delivery_trips t ON t.id = s.trip_id
      WHERE t.driver_id = ? AND p.provider = '`+entity.PaymentCOD+`' AND p.status = 'paid'`+held+`) c`, driverID, driverID, driverID).Scan(&now).Error
	if err != nil {
		return nil, err
	}
	out := &entity.DriverSummary{Remaining: now.Remaining, ToCollect: now.ToCollect, CashHeld: now.CashHeld, Branch: now.Branch}
	// A trip ends after its last stop, so older trips have nothing to add.
	err = db.Raw(`
SELECT (s.finished_at AT TIME ZONE 'Asia/Jakarta')::date AS date, count(*) FILTER (WHERE s.status = 'delivered') AS delivered,
       count(*) FILTER (WHERE s.status = 'failed') AS failed
FROM delivery_trips t JOIN delivery_stops s ON s.trip_id = t.id
WHERE t.driver_id = ? AND (t.status = 'on_road' OR t.finished_at >= ?) AND s.finished_at >= ?
GROUP BY 1 ORDER BY 1`, driverID, from, from).Scan(&out.Days).Error
	return out, err
}

func (r *Repository) Trip(ctx context.Context, id string) (*entity.DeliveryTrip, error) {
	row, err := one[tripRow](r.db.WithContext(ctx).Raw(trips+" WHERE t.id = ? AND "+branch.OwnedCond(ctx, "t.branch_id"), id))
	if err != nil {
		return nil, err
	}
	t := row.toEntity()
	if t.Stops, err = r.Stops(ctx, nil, id); err != nil {
		return nil, err
	}
	t.Position, err = r.position(ctx, id)
	return &t, err
}

func (r *Repository) LockTrip(ctx context.Context, tx *gorm.DB, id string) (*entity.DeliveryTrip, error) {
	if _, err := one[string](tx.WithContext(ctx).Raw("SELECT id FROM delivery_trips WHERE id = ? AND "+branch.OwnedCond(ctx, "branch_id")+" FOR UPDATE", id)); err != nil {
		return nil, err
	}
	row, err := one[tripRow](tx.WithContext(ctx).Raw(trips+" WHERE t.id = ?", id))
	if err != nil {
		return nil, err
	}
	t := row.toEntity()
	return &t, nil
}

func (r *Repository) Stops(ctx context.Context, tx *gorm.DB, tripID string) ([]entity.DeliveryStop, error) {
	out := []entity.DeliveryStop{}
	err := r.conn(ctx, tx).Raw(`
SELECT id, trip_id, order_id, seq, status, fail_reason, note, receiver_name, photo_url, finished_at
FROM delivery_stops WHERE trip_id = ? ORDER BY seq, id`, tripID).Scan(&out).Error
	return out, err
}

func (r *Repository) SaveTrip(ctx context.Context, tx *gorm.DB, t *entity.DeliveryTrip, actor string, create bool) error {
	db := tx.WithContext(ctx)
	if create {
		t.ID = utils.NewID()
		if err := db.Exec("INSERT INTO delivery_trips (id, number, driver_id, branch_id, notes, created_by) VALUES (?, ?, ?, ?, ?, ?)",
			t.ID, t.Number, t.Driver.ID, t.BranchID, t.Notes, actor).Error; err != nil {
			return err
		}
	} else {
		if err := db.Exec("UPDATE delivery_trips SET driver_id = ?, branch_id = ?, notes = ?, updated_at = now() WHERE id = ?",
			t.Driver.ID, t.BranchID, t.Notes, t.ID).Error; err != nil {
			return err
		}
		if err := db.Exec("DELETE FROM delivery_stops WHERE trip_id = ?", t.ID).Error; err != nil {
			return err
		}
	}
	for i := range t.Stops {
		s := &t.Stops[i]
		s.ID, s.TripID, s.Seq = utils.NewID(), t.ID, i+1
		if err := db.Exec("INSERT INTO delivery_stops (id, trip_id, order_id, seq) VALUES (?, ?, ?, ?)", s.ID, s.TripID, s.OrderID, s.Seq).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) AddStop(ctx context.Context, tx *gorm.DB, tripID, orderID string) error {
	db := tx.WithContext(ctx)
	if err := db.Exec(`INSERT INTO delivery_stops (id, trip_id, order_id, seq)
		SELECT ?, ?, ?, COALESCE(max(seq), 0) + 1 FROM delivery_stops WHERE trip_id = ?`, utils.NewID(), tripID, orderID, tripID).Error; err != nil {
		return err
	}
	return db.Exec("UPDATE delivery_trips SET updated_at = now() WHERE id = ?", tripID).Error
}

func (r *Repository) SetTripStatus(ctx context.Context, tx *gorm.DB, id string, to entity.TripStatus, at time.Time) error {
	set := map[string]any{"status": string(to), "updated_at": at}
	switch to {
	case entity.TripOnRoad:
		set["started_at"] = at
	case entity.TripDone, entity.TripCancelled:
		set["finished_at"] = at
	}
	return tx.WithContext(ctx).Table("delivery_trips").Where("id = ?", id).Updates(set).Error
}

func (r *Repository) SaveStop(ctx context.Context, tx *gorm.DB, s *entity.DeliveryStop) error {
	return tx.WithContext(ctx).Table("delivery_stops").Where("id = ?", s.ID).Updates(map[string]any{"status": string(s.Status),
		"fail_reason": s.FailReason, "note": s.Note, "receiver_name": s.ReceiverName, "photo_url": s.PhotoURL, "finished_at": s.FinishedAt}).Error
}

func (r *Repository) PinOrder(ctx context.Context, orderID string, p entity.Point) error {
	return r.db.WithContext(ctx).Exec(`UPDATE orders SET shipping_address = shipping_address ||
		jsonb_build_object('latitude', CAST(? AS double precision), 'longitude', CAST(? AS double precision))
		WHERE id = ? AND shipping_address IS NOT NULL`, p.Latitude, p.Longitude, orderID).Error
}

func (r *Repository) HeldCash(ctx context.Context, tx *gorm.DB, tripID string) ([]string, error) {
	var ids []string
	err := tx.WithContext(ctx).Raw("SELECT p.id FROM delivery_trips t CROSS JOIN LATERAL (SELECT p.id "+cashOf+held+") p WHERE t.id = ? ORDER BY 1", tripID).Scan(&ids).Error
	return ids, err
}

func (r *Repository) SetPosition(ctx context.Context, tripID, driverID string, p entity.DriverPosition) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`
INSERT INTO delivery_positions (trip_id, latitude, longitude, accuracy, updated_at)
SELECT id, ?, ?, ?, ? FROM delivery_trips WHERE id = ? AND driver_id = ? AND status = 'on_road'
ON CONFLICT (trip_id) DO UPDATE SET latitude = excluded.latitude, longitude = excluded.longitude,
    accuracy = excluded.accuracy, updated_at = excluded.updated_at`, p.Latitude, p.Longitude, p.Accuracy, clock.Now(), tripID, driverID)
	return res.RowsAffected > 0, res.Error
}

// position is where the driver last was; nil before the first report.
func (r *Repository) position(ctx context.Context, tripID string) (*entity.DriverPosition, error) {
	p, err := one[entity.DriverPosition](r.db.WithContext(ctx).Raw(
		"SELECT latitude, longitude, accuracy, updated_at FROM delivery_positions WHERE trip_id = ?", tripID))
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return p, err
}
