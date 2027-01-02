package marketplace

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/utils"
)

func (r *Repository) LockOrder(ctx context.Context, tx *gorm.DB, shopID, number string) error {
	return tx.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 31))", shopID+"/"+number).Error
}

func orders(db *gorm.DB) *gorm.DB {
	return db.Table("marketplace_orders o").Select(`o.*, s.name AS shop, b.name AS branch, w.name AS warehouse, c.name AS cash_account`).
		Joins("JOIN marketplace_shops s ON s.id = o.shop_id").
		Joins("JOIN branches b ON b.id = o.branch_id").
		Joins("JOIN warehouses w ON w.id = o.warehouse_id").
		Joins("JOIN cash_accounts c ON c.id = o.cash_account_id")
}

func (r *Repository) OrderByNumber(ctx context.Context, tx *gorm.DB, shopID, number string) (*entity.MarketplaceOrder, error) {
	return none(r.read(r.conn(ctx, tx), orders(r.conn(ctx, tx)).Where("o.shop_id = ? AND o.number = ?", shopID, number)))
}

func (r *Repository) Order(ctx context.Context, tx *gorm.DB, id string) (*entity.MarketplaceOrder, error) {
	db := r.conn(ctx, tx)
	return r.read(db, branch.Owned(ctx, orders(db), "o.branch_id").Where("o.id = ?", id))
}

func (r *Repository) read(db, q *gorm.DB) (*entity.MarketplaceOrder, error) {
	var o entity.MarketplaceOrder
	if err := q.Take(&o).Error; err != nil {
		return nil, err
	}
	if err := lines(db, []*entity.MarketplaceOrder{&o}); err != nil {
		return nil, err
	}
	if err := db.Table("marketplace_returns r").Select("r.*, COALESCE(a.name, '') AS created_name").
		Joins("LEFT JOIN admins a ON a.id = r.created_by").Where("r.order_id = ?", o.ID).Order("r.created_at, r.id").
		Scan(&o.Returns).Error; err != nil {
		return nil, err
	}
	for i := range o.Returns {
		if err := db.Table("marketplace_return_lines").Where("return_id = ?", o.Returns[i].ID).Order("id").
			Scan(&o.Returns[i].Lines).Error; err != nil {
			return nil, err
		}
	}
	return &o, db.Table("marketplace_order_events e").Select("e.at, e.event, e.note, COALESCE(a.name, '') AS admin").
		Joins("LEFT JOIN admins a ON a.id = e.admin_id").Where("e.order_id = ?", o.ID).Order("e.id").Scan(&o.Events).Error
}

func lines(db *gorm.DB, list []*entity.MarketplaceOrder) error {
	ids, at := make([]string, len(list)), make(map[string]*entity.MarketplaceOrder, len(list))
	for i, o := range list {
		ids[i], at[o.ID] = o.ID, o
	}
	var rows []entity.MarketplaceOrderLine
	if err := db.Table("marketplace_order_lines l").Select(`l.*, COALESCE(CAST(p.id AS text), '') AS product_id, COALESCE(p.name, '') AS product,
			COALESCE(v.sku, '') AS variant_sku, x.image_url`).
		Joins("JOIN marketplace_listings x ON x.id = l.listing_id").
		Joins("LEFT JOIN product_variants v ON v.id = l.variant_id").
		Joins("LEFT JOIN products p ON p.id = v.product_id").
		Where("l.order_id IN ?", ids).Order("l.order_id, l.line_number").Scan(&rows).Error; err != nil {
		return err
	}
	for _, l := range rows {
		at[l.OrderID].Lines = append(at[l.OrderID].Lines, l)
	}
	return nil
}

// attention is what staff must act on.
const attention = "(o.hold IN ('unmapped', 'stock') OR o.goods_open OR o.cancel_requested OR o.return_requested)"

func (r *Repository) Orders(ctx context.Context, f entity.MarketplaceOrderFilter) (*entity.MarketplaceOrderList, error) {
	out := &entity.MarketplaceOrderList{Items: []entity.MarketplaceOrder{}}
	db := r.db.WithContext(ctx)
	count := branch.Where(ctx, db.Table("marketplace_orders o"), "o.branch_id").Where(attention)
	q := branch.Where(ctx, orders(db), "o.branch_id")
	if f.ShopID != "" {
		q, count = q.Where("o.shop_id = ?", f.ShopID), count.Where("o.shop_id = ?", f.ShopID)
	}
	var n int64
	if err := count.Count(&n).Error; err != nil {
		return nil, err
	}
	out.Attention = int(n)
	if f.Attention {
		q = q.Where(attention)
	}
	if len(f.Statuses) > 0 {
		q = q.Where("o.status IN ?", f.Statuses)
	}
	// Days are WIB.
	if f.From != nil {
		q = q.Where("o.ordered_at >= CAST(? AS timestamp) AT TIME ZONE 'Asia/Jakarta'", f.From.Format(time.DateOnly))
	}
	if f.To != nil {
		q = q.Where("o.ordered_at < CAST(? AS timestamp) AT TIME ZONE 'Asia/Jakarta'", f.To.AddDate(0, 0, 1).Format(time.DateOnly))
	}
	if f.Search != "" {
		p := "%" + escapeLike(f.Search) + "%"
		q = q.Where(`(o.number ILIKE ? OR o.buyer ILIKE ? OR o.recipient ILIKE ? OR o.tracking_no ILIKE ? OR EXISTS (
			SELECT 1 FROM marketplace_order_lines l WHERE l.order_id = o.id AND (l.name ILIKE ? OR l.sku ILIKE ?)))`, p, p, p, p, p, p)
	}
	if err := q.Order("o.ordered_at DESC, o.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).Scan(&out.Items).Error; err != nil {
		return nil, err
	}
	if len(out.Items) > f.Limit {
		out.Items, out.HasMore = out.Items[:f.Limit], true
	}
	if len(out.Items) == 0 {
		return out, nil
	}
	list := make([]*entity.MarketplaceOrder, len(out.Items))
	for i := range out.Items {
		list[i] = &out.Items[i]
	}
	return out, lines(db, list)
}

func (r *Repository) Held(ctx context.Context, mode, listingID string, limit int) ([]string, error) {
	q := r.db.WithContext(ctx).Table("marketplace_orders o").Joins("JOIN marketplace_shops s ON s.id = o.shop_id").
		Where("o.hold IN ('unmapped', 'stock') AND s.status = 'connected' AND s.mode = ?", mode)
	if listingID != "" {
		q = q.Where("EXISTS (SELECT 1 FROM marketplace_order_lines l WHERE l.order_id = o.id AND l.listing_id = ?)", listingID)
	}
	var out []string
	// The oldest sale gets the stock first.
	return out, q.Order("o.ordered_at, o.id").Limit(limit).Pluck("o.id", &out).Error
}

func (r *Repository) Reserved(ctx context.Context, shopID string) ([]string, error) {
	var out []string
	return out, r.db.WithContext(ctx).Table("marketplace_orders").Where("shop_id = ? AND stock_state = 'reserved'", shopID).
		Order("id").Pluck("id", &out).Error
}

func (r *Repository) CreateOrder(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error {
	return tx.WithContext(ctx).Table("marketplace_orders").Create(o).Error
}

func (r *Repository) UpdateOrder(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error {
	o.UpdatedAt = clock.Now()
	return tx.WithContext(ctx).Table("marketplace_orders").Where("id = ?", o.ID).Select("*").
		Omit("id", "created_at").Updates(o).Error
}

func (r *Repository) ReplaceLines(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error {
	db := tx.WithContext(ctx)
	if err := db.Exec("DELETE FROM marketplace_order_lines WHERE order_id = ?", o.ID).Error; err != nil {
		return err
	}
	return db.Table("marketplace_order_lines").Create(&o.Lines).Error
}

func (r *Repository) UpdateLines(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error {
	for _, l := range o.Lines {
		if err := tx.WithContext(ctx).Exec("UPDATE marketplace_order_lines SET variant_id = ?, cogs_amount = ?, returned_qty = ? WHERE id = ?",
			l.VariantID, l.CogsAmount, l.ReturnedQty, l.ID).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) AddEvent(ctx context.Context, tx *gorm.DB, orderID, event, note string, adminID *string) error {
	return tx.WithContext(ctx).Exec("INSERT INTO marketplace_order_events (order_id, at, event, note, admin_id) VALUES (?, ?, ?, ?, ?)",
		orderID, clock.Now(), event, note, adminID).Error
}

func (r *Repository) Allocations(ctx context.Context, tx *gorm.DB, orderID string) ([]repository.MarketplaceAllocation, error) {
	var out []repository.MarketplaceAllocation
	return out, tx.WithContext(ctx).Raw(`SELECT a.* FROM marketplace_allocations a JOIN marketplace_order_lines l ON l.id = a.line_id
		WHERE l.order_id = ? ORDER BY a.id`, orderID).Scan(&out).Error
}

func (r *Repository) SaveAllocations(ctx context.Context, tx *gorm.DB, list []repository.MarketplaceAllocation) error {
	rows := make([]map[string]any, len(list))
	for i, a := range list {
		rows[i] = map[string]any{"id": utils.NewID(), "line_id": a.LineID, "variant_id": a.VariantID, "warehouse_id": a.WarehouseID,
			"batch_id": a.BatchID, "qty_base": a.QtyBase}
	}
	return tx.WithContext(ctx).Table("marketplace_allocations").Create(rows).Error
}

func (r *Repository) DeleteAllocations(ctx context.Context, tx *gorm.DB, orderID string) error {
	return tx.WithContext(ctx).Exec("DELETE FROM marketplace_allocations WHERE line_id IN (SELECT id FROM marketplace_order_lines WHERE order_id = ?)",
		orderID).Error
}

func (r *Repository) CreateReturn(ctx context.Context, tx *gorm.DB, x *entity.MarketplaceReturn) error {
	db := tx.WithContext(ctx)
	if err := db.Table("marketplace_returns").Create(x).Error; err != nil || len(x.Lines) == 0 {
		return err
	}
	return db.Table("marketplace_return_lines").Create(&x.Lines).Error
}
