package order

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	repopayment "sa-ecommerce/server/internal/repository/payment"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.OrderRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) conn(tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return r.db
}

func (r *Repository) CreateCheckout(ctx context.Context, tx *gorm.DB, c *entity.Checkout) error {
	c.ID = utils.NewID()
	m := model.Checkout(*c)
	if err := r.conn(tx).WithContext(ctx).Create(&m).Error; err != nil {
		return err
	}
	c.CreatedAt = m.CreatedAt
	return nil
}

func (r *Repository) CheckoutByKey(ctx context.Context, key string) (*entity.Checkout, error) {
	var m model.Checkout
	if err := r.db.WithContext(ctx).Where("idempotency_key = ?", key).Take(&m).Error; err != nil {
		return nil, err
	}
	c := entity.Checkout(m)
	return &c, nil
}

// lockCheckout is taken before any order of it.
func lockCheckout(db *gorm.DB, id string) error {
	var got string
	err := db.Raw("SELECT id FROM checkouts WHERE id = ? FOR UPDATE", id).Scan(&got).Error
	if err == nil && got == "" {
		err = gorm.ErrRecordNotFound
	}
	return err
}

func (r *Repository) OfCheckout(ctx context.Context, tx *gorm.DB, checkoutID string) ([]*entity.Order, error) {
	conn := r.conn(tx)
	db := conn.WithContext(ctx)
	if tx != nil {
		if err := lockCheckout(db, checkoutID); err != nil {
			return nil, err
		}
	}
	var ids []string
	if err := db.Raw("SELECT id FROM orders WHERE checkout_id = ? ORDER BY id", checkoutID).Scan(&ids).Error; err != nil {
		return nil, err
	}
	out := make([]*entity.Order, len(ids))
	for i, id := range ids {
		var err error
		if out[i], err = r.find(ctx, conn, tx != nil, "id = ?", id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	o.ID = utils.NewID()
	m := model.ToOrderModel(o)
	db := r.conn(tx).WithContext(ctx)
	if err := db.Create(m).Error; err != nil {
		return err
	}
	o.CreatedAt, o.UpdatedAt = m.CreatedAt, m.UpdatedAt
	if o.ShippingProvider != "" {
		if err := db.Create(&model.OrderShippingProvider{OrderID: o.ID, Provider: o.ShippingProvider, ServiceGroup: o.ServiceGroup}).Error; err != nil {
			return err
		}
	}
	if o.COD {
		if err := db.Exec("INSERT INTO order_cods (order_id) VALUES (?)", o.ID).Error; err != nil {
			return err
		}
	}
	items := make([]*model.OrderItem, len(o.Items))
	for i := range o.Items {
		o.Items[i].ID = utils.NewID()
		o.Items[i].OrderID = o.ID
		items[i] = model.ToOrderItemModel(&o.Items[i])
	}
	if len(items) == 0 {
		return nil
	}
	if err := db.Create(items).Error; err != nil {
		return err
	}
	return saveSnapshots(db, o.Items)
}

// maxShipmentEvents is far more steps than a parcel takes.
const maxShipmentEvents = 100

func (r *Repository) FindByNo(ctx context.Context, tx *gorm.DB, orderNo string) (*entity.Order, error) {
	return r.find(ctx, r.conn(tx), false, "order_no = ?", orderNo)
}

func (r *Repository) NoByTracking(ctx context.Context, courierCode, trackingNo string) (string, error) {
	var no string
	err := r.db.WithContext(ctx).Raw(`
SELECT o.order_no FROM shipments s JOIN orders o ON o.id = s.order_id
WHERE s.tracking_no = @tracking AND s.tracking_no <> '' AND s.courier_code <> @store
  AND (@courier = '' OR s.courier_code = @courier)
ORDER BY (o.status = @shipped) DESC, s.created_at DESC LIMIT 1`,
		map[string]any{"tracking": trackingNo, "courier": courierCode, "store": entity.CourierStore,
			"shipped": string(entity.OrderShipped)}).Scan(&no).Error
	if err == nil && no == "" {
		err = gorm.ErrRecordNotFound
	}
	return no, err
}

func (r *Repository) Lock(ctx context.Context, tx *gorm.DB, id string) (*entity.Order, error) {
	var checkout string
	db := tx.WithContext(ctx)
	if err := db.Raw("SELECT checkout_id FROM orders WHERE id = ?", id).Scan(&checkout).Error; err != nil {
		return nil, err
	}
	if checkout == "" {
		return nil, gorm.ErrRecordNotFound
	}
	if err := lockCheckout(db, checkout); err != nil {
		return nil, err
	}
	return r.find(ctx, tx, true, "id = ?", id)
}

// find loads one order with its items, latest payment and, unless locked,
// its status history, all on conn.
func (r *Repository) find(ctx context.Context, conn *gorm.DB, lock bool, where string, arg any) (*entity.Order, error) {
	q := conn.WithContext(ctx)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var m model.Order
	if err := q.Where(where, arg).Take(&m).Error; err != nil {
		return nil, err
	}
	o := m.ToEntity()
	db := conn.WithContext(ctx)
	if err := r.loadItems(db, []*entity.Order{o}); err != nil {
		return nil, err
	}
	var p model.Payment
	// An order that costs nothing has no part of the payment, yet waits for it.
	err := db.Where(`checkout_id = ? AND (EXISTS (
	SELECT 1 FROM payment_orders po WHERE po.payment_id = payments.id AND po.order_id = ?) OR ?)`,
		o.CheckoutID, o.ID, o.Status == entity.OrderPendingPayment).Order("created_at DESC").Limit(1).Take(&p).Error
	if err == nil {
		o.Payment = p.ToEntity()
		if err := repopayment.LoadTransfer(db, o.Payment); err != nil {
			return nil, err
		}
		if !lock {
			if err := repopayment.LoadCode(db, o.Payment); err != nil {
				return nil, err
			}
		}
	} else if err != gorm.ErrRecordNotFound {
		return nil, err
	}
	if err := r.loadShipments(db, []*entity.Order{o}); err != nil {
		return nil, err
	}
	if err := r.loadRequests(db, []*entity.Order{o}); err != nil {
		return nil, err
	}
	if err := r.loadCODs(db, []*entity.Order{o}); err != nil {
		return nil, err
	}
	if err := r.loadDeliveries(db, []*entity.Order{o}); err != nil {
		return nil, err
	}
	var sp []model.OrderShippingProvider
	if err := db.Where("order_id = ?", o.ID).Limit(1).Find(&sp).Error; err != nil {
		return nil, err
	}
	if len(sp) > 0 {
		o.ShippingProvider, o.ServiceGroup = sp[0].Provider, sp[0].ServiceGroup
	}
	var bk []model.ShipmentBooking
	if err := db.Where("order_id = ?", o.ID).Order("created_at DESC").Limit(1).Find(&bk).Error; err != nil {
		return nil, err
	}
	if len(bk) > 0 {
		o.Booking = bk[0].ToEntity()
	}
	var acc model.OrderRefundAccount
	if err := db.Where("order_id = ?", o.ID).Limit(1).Find(&acc).Error; err != nil {
		return nil, err
	}
	if acc.OrderID != "" {
		o.RefundAccount = acc.ToEntity()
	}
	var inv model.Invoice
	if err := db.Where("order_id = ?", o.ID).Limit(1).Find(&inv).Error; err != nil {
		return nil, err
	}
	if inv.Number != "" {
		o.Invoice = &entity.Invoice{OrderID: inv.OrderID, Number: inv.Number, IssuedAt: inv.IssuedAt}
	}
	var promos []model.OrderPromotion
	if err := db.Where("order_id = ?", o.ID).Order("promotion_id").Find(&promos).Error; err != nil {
		return nil, err
	}
	for i := range promos {
		o.Promotions = append(o.Promotions, promos[i].ToEntity())
	}
	if lock {
		// Locked to change it: the history is not needed.
		return o, nil
	}
	if err := loadShipmentEvents(db, o); err != nil {
		return nil, err
	}
	if err := loadBranches(db, []*entity.Order{o}); err != nil {
		return nil, err
	}
	if err := loadSiblings(db, o); err != nil {
		return nil, err
	}
	var hs []model.OrderStatusHistory
	if err := db.Where("order_id = ?", o.ID).Order("created_at, id").Find(&hs).Error; err != nil {
		return nil, err
	}
	o.History = make([]entity.OrderStatusHistory, len(hs))
	for i := range hs {
		o.History[i] = hs[i].ToEntity()
	}
	return o, nil
}

func (r *Repository) loadItems(db *gorm.DB, orders []*entity.Order) error {
	if len(orders) == 0 {
		return nil
	}
	ids := make([]string, len(orders))
	byID := make(map[string]*entity.Order, len(orders))
	for i, o := range orders {
		ids[i] = o.ID
		byID[o.ID] = o
	}
	var items []model.OrderItem
	if err := db.Where("order_id IN ?", ids).Order("id").Find(&items).Error; err != nil {
		return err
	}
	for i := range items {
		o := byID[items[i].OrderID]
		o.Items = append(o.Items, items[i].ToEntity())
	}
	return nil
}

func (r *Repository) loadShipments(db *gorm.DB, orders []*entity.Order) error {
	if len(orders) == 0 {
		return nil
	}
	ids := make([]string, len(orders))
	byID := make(map[string]*entity.Order, len(orders))
	for i, o := range orders {
		ids[i] = o.ID
		byID[o.ID] = o
	}
	var rows []model.Shipment
	if err := db.Where("order_id IN ?", ids).Find(&rows).Error; err != nil {
		return err
	}
	for i := range rows {
		byID[rows[i].OrderID].Shipment = rows[i].ToEntity()
	}
	return nil
}

// loadShipmentEvents leaves out what was reported for a tracking number that
// has been corrected since.
func loadShipmentEvents(db *gorm.DB, o *entity.Order) error {
	if o.Shipment == nil {
		return nil
	}
	var rows []model.ShipmentEvent
	err := db.Where("order_id = ? AND (tracking_no = ? OR source = ?)", o.ID, o.Shipment.TrackingNo, entity.ShipmentFromAdmin).
		Order("happened_at DESC, created_at DESC").Limit(maxShipmentEvents).Find(&rows).Error
	if err != nil {
		return err
	}
	o.Shipment.Events = make([]entity.ShipmentEvent, len(rows))
	for i := range rows {
		o.Shipment.Events[i] = rows[i].ToEntity()
	}
	return nil
}

func (r *Repository) AddShipmentEvent(ctx context.Context, tx *gorm.DB, e *entity.ShipmentEvent) error {
	return tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&model.ShipmentEvent{
		ID: utils.NewID(), OrderID: e.OrderID, TrackingNo: e.TrackingNo, Status: e.Status, Location: e.Location,
		Note: e.Note, Source: e.Source, AdminID: e.AdminID, HappenedAt: e.HappenedAt, CreatedAt: clock.Now()}).Error
}

func (r *Repository) MoveShipmentEvents(ctx context.Context, tx *gorm.DB, orderID, from, to string) error {
	return tx.WithContext(ctx).Model(&model.ShipmentEvent{}).Where("order_id = ? AND tracking_no = ?", orderID, from).
		Update("tracking_no", to).Error
}

func (r *Repository) loadCancelRequests(db *gorm.DB, orders []*entity.Order) error {
	if len(orders) == 0 {
		return nil
	}
	ids := make([]string, len(orders))
	byID := make(map[string]*entity.Order, len(orders))
	for i, o := range orders {
		ids[i] = o.ID
		byID[o.ID] = o
	}
	var rows []model.OrderCancelRequest
	if err := db.Where("order_id IN ?", ids).Find(&rows).Error; err != nil {
		return err
	}
	for i := range rows {
		byID[rows[i].OrderID].CancelRequest = rows[i].ToEntity()
	}
	return nil
}

func (r *Repository) SaveCancelRequest(ctx context.Context, tx *gorm.DB, c *entity.CancelRequest) error {
	return tx.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "order_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "answer", "decided_at", "decided_by"}),
	}).Create(model.ToOrderCancelRequestModel(c)).Error
}

// ofBranch keeps the cancel requests of the branches ctx lists.
func ofBranch(ctx context.Context) string {
	cond := branch.Cond(ctx, "o.branch_id")
	if cond == "TRUE" {
		return cond
	}
	return "EXISTS (SELECT 1 FROM orders o WHERE o.id = c.order_id AND " + cond + ")"
}

func (r *Repository) CountCancelRequests(ctx context.Context, limit int) (int, error) {
	var n int
	// Bounded, and served by the index of pending requests alone.
	err := r.db.WithContext(ctx).Raw(`
SELECT count(*) FROM (
	SELECT 1 FROM order_cancel_requests c WHERE c.status = 'pending' AND `+ofBranch(ctx)+` LIMIT ?
) x`, limit).Scan(&n).Error
	return n, err
}

func (r *Repository) CreateInvoice(ctx context.Context, tx *gorm.DB, inv *entity.Invoice) error {
	return tx.WithContext(ctx).Create(&model.Invoice{OrderID: inv.OrderID, Number: inv.Number, IssuedAt: inv.IssuedAt}).Error
}

func (r *Repository) SaveShipment(ctx context.Context, tx *gorm.DB, s *entity.Shipment) error {
	now := clock.Now()
	m := &model.Shipment{ID: utils.NewID(), OrderID: s.OrderID, CourierCode: s.CourierCode,
		CourierName: s.CourierName, ServiceName: s.ServiceName, TrackingNo: s.TrackingNo,
		CreatedAt: now, UpdatedAt: now}
	err := tx.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "order_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"courier_code", "courier_name", "service_name", "tracking_no", "updated_at"}),
	}).Create(m).Error
	if err != nil {
		return err
	}
	// On conflict the row keeps its id; read it back.
	var saved model.Shipment
	if err := tx.WithContext(ctx).Where("order_id = ?", s.OrderID).Take(&saved).Error; err != nil {
		return err
	}
	*s = *saved.ToEntity()
	return nil
}

func (r *Repository) SetStatus(ctx context.Context, tx *gorm.DB, id string, from, to entity.OrderStatus, at time.Time) (bool, error) {
	updates := map[string]any{"status": string(to), "updated_at": at}
	switch to {
	case entity.OrderPaid:
		updates["paid_at"] = at
	case entity.OrderProcessing:
		updates["processing_at"] = at
	case entity.OrderShipped:
		updates["shipped_at"] = at
	case entity.OrderDelivered:
		updates["delivered_at"] = at
	case entity.OrderCompleted:
		updates["completed_at"] = at
	case entity.OrderCancelled:
		updates["cancelled_at"] = at
	}
	res := tx.WithContext(ctx).Model(&model.Order{}).
		Where("id = ? AND status = ?", id, string(from)).Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *Repository) SetCancelReason(ctx context.Context, tx *gorm.DB, id, reason string) error {
	return tx.WithContext(ctx).Model(&model.Order{}).Where("id = ?", id).
		Update("cancel_reason", reason).Error
}

func (r *Repository) ClearNeedsRefund(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Model(&model.Order{}).Where("id = ?", id).
		Updates(map[string]any{"needs_refund": false, "updated_at": clock.Now()}).Error
}

func (r *Repository) MarkNeedsRefund(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Model(&model.Order{}).Where("id = ?", id).
		Updates(map[string]any{"needs_refund": true, "updated_at": clock.Now()}).Error
}

func (r *Repository) AddHistory(ctx context.Context, tx *gorm.DB, h *entity.OrderStatusHistory) error {
	h.ID = utils.NewID()
	var from *string
	if h.FromStatus != nil {
		s := string(*h.FromStatus)
		from = &s
	}
	m := &model.OrderStatusHistory{ID: h.ID, OrderID: h.OrderID, FromStatus: from, ToStatus: string(h.ToStatus),
		Actor: h.Actor, ActorID: h.ActorID, Note: h.Note}
	if err := tx.WithContext(ctx).Create(m).Error; err != nil {
		return err
	}
	h.CreatedAt = m.CreatedAt
	return nil
}

// matchCustomerQuery keeps orders whose number or a product name has query in it.
func matchCustomerQuery(q *gorm.DB, query string) *gorm.DB {
	if query == "" {
		return q
	}
	like := "%" + escapeLike(query) + "%"
	return q.Where(`order_no ILIKE ? OR EXISTS (
	SELECT 1 FROM order_items oi WHERE oi.order_id = orders.id AND oi.product_name ILIKE ?)`, like, like)
}

func (r *Repository) ListByCustomer(ctx context.Context, f entity.CustomerOrderFilter) ([]entity.Order, bool, error) {
	var rows []model.Order
	db := r.db.WithContext(ctx)
	q := db.Where("customer_id = ?", f.CustomerID)
	if statuses, _ := f.Tab.Statuses(); statuses != nil {
		q = q.Where("status IN ?", statuses)
	}
	q = matchCustomerQuery(q, f.Query)
	if err := q.Order("created_at DESC, id DESC").Limit(f.Limit + 1).Offset((f.Page - 1) * f.Limit).
		Find(&rows).Error; err != nil {
		return nil, false, err
	}
	hasMore := len(rows) > f.Limit
	if hasMore {
		rows = rows[:f.Limit]
	}
	out := make([]entity.Order, len(rows))
	ptrs := make([]*entity.Order, len(rows))
	for i := range rows {
		out[i] = *rows[i].ToEntity()
		ptrs[i] = &out[i]
	}
	if err := r.loadItems(db, ptrs); err != nil {
		return nil, false, err
	}
	if err := r.loadCODs(db, ptrs); err != nil {
		return nil, false, err
	}
	if err := loadBranches(db, ptrs); err != nil {
		return nil, false, err
	}
	return out, hasMore, r.loadRequests(db, ptrs)
}

func (r *Repository) CountByTab(ctx context.Context, customerID, query string) (map[entity.OrderTab]int, error) {
	var rows []struct {
		Status string
		N      int
	}
	q := r.db.WithContext(ctx).Model(&model.Order{}).Select("status, count(*) AS n").
		Where("customer_id = ?", customerID)
	if err := matchCustomerQuery(q, query).Group("status").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := map[entity.OrderTab]int{}
	for _, t := range entity.OrderTabs {
		out[t] = 0
	}
	for _, row := range rows {
		if t := entity.TabOf(entity.OrderStatus(row.Status)); t != entity.TabAll {
			out[t] += row.N
		}
	}
	return out, nil
}

func (r *Repository) ListAdmin(ctx context.Context, f entity.AdminOrderFilter) ([]entity.Order, bool, error) {
	var rows []model.Order
	db := r.db.WithContext(ctx)
	q := branch.Where(ctx, db.Model(&model.Order{}), "branch_id")
	if len(f.Statuses) > 0 {
		q = q.Where("status IN ?", f.Statuses)
	}
	if f.NeedsRefund {
		q = q.Where("needs_refund")
	}
	if f.CancelRequested {
		q = q.Where("id IN (SELECT order_id FROM order_cancel_requests WHERE status = 'pending')")
	}
	if f.TransferReview {
		q = q.Where("id IN (" + underReview + ")")
	}
	if f.CustomerID != "" {
		q = q.Where("customer_id = ?", f.CustomerID)
	}
	if !f.From.IsZero() {
		q = q.Where("created_at >= ?", f.From)
	}
	if !f.To.IsZero() {
		q = q.Where("created_at < ?", f.To)
	}
	if f.Query != "" {
		like := "%" + escapeLike(f.Query) + "%"
		match := db.Where(`order_no ILIKE ? OR contact_name ILIKE ? OR email ILIKE ? OR phone ILIKE ?
	OR EXISTS (SELECT 1 FROM shipments s WHERE s.order_id = orders.id AND s.tracking_no ILIKE ?)
	OR EXISTS (SELECT 1 FROM invoices i WHERE i.order_id = orders.id AND i.number ILIKE ?)`,
			like, like, like, like, like, like)
		if amount, ok := amountIn(f.Query); ok {
			match = match.Or(`id IN (SELECT x.order_id FROM bank_transfers t JOIN payment_orders x ON x.payment_id = t.payment_id WHERE t.amount = ?)`, amount)
		}
		q = q.Where(match)
	}
	if err := q.Order("created_at DESC, id DESC").Limit(f.Limit + 1).Offset((f.Page - 1) * f.Limit).
		Find(&rows).Error; err != nil {
		return nil, false, err
	}
	hasMore := len(rows) > f.Limit
	if hasMore {
		rows = rows[:f.Limit]
	}
	out := make([]entity.Order, len(rows))
	ptrs := make([]*entity.Order, len(rows))
	for i := range rows {
		out[i] = *rows[i].ToEntity()
		ptrs[i] = &out[i]
	}
	if err := r.loadItems(db, ptrs); err != nil {
		return nil, false, err
	}
	if err := r.loadRequests(db, ptrs); err != nil {
		return nil, false, err
	}
	if err := r.loadCODs(db, ptrs); err != nil {
		return nil, false, err
	}
	if err := r.loadDeliveries(db, ptrs); err != nil {
		return nil, false, err
	}
	if err := loadBranches(db, ptrs); err != nil {
		return nil, false, err
	}
	return out, hasMore, r.loadShipments(db, ptrs)
}

func (r *Repository) CountByStatus(ctx context.Context) (map[entity.OrderStatus]int, int, error) {
	var rows []struct {
		Status string
		N      int
		Refund int
	}
	// order_status_counts is kept by a trigger on orders (16 shards per status and branch):
	// the orders table itself is never counted.
	if err := branch.Where(ctx, r.db.WithContext(ctx).Table("order_status_counts"), "branch_id").
		Select("status, sum(n) AS n, sum(refund) AS refund").
		Group("status").Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := map[entity.OrderStatus]int{}
	for _, s := range entity.AdminOrderStatuses {
		out[s] = 0
	}
	refund := 0
	for _, row := range rows {
		out[entity.OrderStatus(row.Status)] = row.N
		refund += row.Refund
	}
	return out, refund, nil
}

func (r *Repository) DueForCompletion(ctx context.Context, tx *gorm.DB, deliveredBefore time.Time, skip []string) (string, error) {
	// Orders delivered before the column existed have no delivered_at: their last change stands in.
	return lockDue(ctx, tx, "o.id", entity.OrderDelivered, "COALESCE(o.delivered_at, o.updated_at)", deliveredBefore, skip, "")
}

// lockDue is the order (id "o.id") or the checkout ("c.id") of a status whose
// moment is furthest before t. The checkout alone is locked: orders come after it.
func lockDue(ctx context.Context, tx *gorm.DB, id string, status entity.OrderStatus, moment string, t time.Time, skip []string, unless string) (string, error) {
	q := "SELECT " + id + " FROM orders o JOIN checkouts c ON c.id = o.checkout_id WHERE o.status = ? AND " + moment + " < ?"
	args := []any{string(status), t}
	if unless != "" {
		q += " AND NOT EXISTS (" + unless + ")"
	}
	if len(skip) > 0 {
		q, args = q+" AND "+id+" NOT IN ?", append(args, skip)
	}
	var got string
	err := tx.WithContext(ctx).Raw(q+" ORDER BY "+moment+" LIMIT 1 FOR UPDATE OF c SKIP LOCKED", args...).Scan(&got).Error
	return got, err
}

// escapeLike makes % and _ in a search match themselves.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

func (r *Repository) DueForExpiry(ctx context.Context, tx *gorm.DB, now time.Time, skip []string) (string, error) {
	// Someone who says they paid is not cancelled before the store has looked.
	return lockDue(ctx, tx, "c.id", entity.OrderPendingPayment, "o.expires_at", now, skip,
		`SELECT 1 FROM payments p JOIN bank_transfers t ON t.payment_id = p.id AND t.status = 'submitted'
		WHERE p.checkout_id = c.id AND p.status = 'pending'`)
}
