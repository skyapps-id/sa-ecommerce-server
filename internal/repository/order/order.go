package order

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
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

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	o.ID = utils.NewID()
	m := model.ToOrderModel(o)
	db := r.conn(tx).WithContext(ctx)
	if err := db.Create(m).Error; err != nil {
		return err
	}
	o.CreatedAt, o.UpdatedAt = m.CreatedAt, m.UpdatedAt
	items := make([]*model.OrderItem, len(o.Items))
	for i := range o.Items {
		o.Items[i].ID = utils.NewID()
		o.Items[i].OrderID = o.ID
		items[i] = model.ToOrderItemModel(&o.Items[i])
	}
	if len(items) == 0 {
		return nil
	}
	return db.Create(items).Error
}

func (r *Repository) FindByNo(ctx context.Context, tx *gorm.DB, orderNo string) (*entity.Order, error) {
	return r.find(ctx, r.conn(tx), false, "order_no = ?", orderNo)
}

func (r *Repository) FindByIdempotencyKey(ctx context.Context, tx *gorm.DB, key string) (*entity.Order, error) {
	return r.find(ctx, r.conn(tx), false, "idempotency_key = ?", key)
}

func (r *Repository) Lock(ctx context.Context, tx *gorm.DB, id string) (*entity.Order, error) {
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
	err := db.Where("order_id = ?", o.ID).Order("created_at DESC").Limit(1).Take(&p).Error
	if err == nil {
		o.Payment = p.ToEntity()
	} else if err != gorm.ErrRecordNotFound {
		return nil, err
	}
	if lock {
		// Locked to change it: the history is not needed.
		return o, nil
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

func (r *Repository) SetStatus(ctx context.Context, tx *gorm.DB, id string, from, to entity.OrderStatus, at time.Time) (bool, error) {
	updates := map[string]any{"status": string(to), "updated_at": at}
	switch to {
	case entity.OrderPaid:
		updates["paid_at"] = at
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

func (r *Repository) MarkNeedsRefund(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Model(&model.Order{}).Where("id = ?", id).
		Updates(map[string]any{"needs_refund": true, "updated_at": time.Now().UTC()}).Error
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

func (r *Repository) ListByCustomer(ctx context.Context, f entity.CustomerOrderFilter) ([]entity.Order, bool, error) {
	var rows []model.Order
	db := r.db.WithContext(ctx)
	q := db.Where("customer_id = ?", f.CustomerID)
	if statuses, _ := f.Tab.Statuses(); statuses != nil {
		q = q.Where("status IN ?", statuses)
	}
	if f.Query != "" {
		like := "%" + escapeLike(f.Query) + "%"
		q = q.Where(`order_no ILIKE ? OR EXISTS (
	SELECT 1 FROM order_items oi WHERE oi.order_id = orders.id AND oi.product_name ILIKE ?)`, like, like)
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
	return out, hasMore, r.loadItems(db, ptrs)
}

func (r *Repository) CountByTab(ctx context.Context, customerID string) (map[entity.OrderTab]int, error) {
	var rows []struct {
		Status string
		N      int
	}
	if err := r.db.WithContext(ctx).Model(&model.Order{}).Select("status, count(*) AS n").
		Where("customer_id = ?", customerID).Group("status").Scan(&rows).Error; err != nil {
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

// escapeLike makes % and _ in a search match themselves.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

func (r *Repository) DueForExpiry(ctx context.Context, tx *gorm.DB, now time.Time, limit int) ([]string, error) {
	var ids []string
	err := tx.WithContext(ctx).Raw(`
SELECT id FROM orders
WHERE status = ? AND expires_at < ?
ORDER BY expires_at
LIMIT ?
FOR UPDATE SKIP LOCKED`, string(entity.OrderPendingPayment), now, limit).Scan(&ids).Error
	return ids, err
}
