// Package branch keeps the branches and their shipping (RFC 0027).
package branch

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	scope "sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.BranchRepository = (*Repository)(nil)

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

type row struct {
	ID              string
	Code            string
	Name            string
	City            string
	Phone           string
	IsHq            bool
	IsActive        bool
	Address         string
	Latitude        *float64
	Longitude       *float64
	OnlineWarehouse string
	CreatedAt       time.Time
}

func (m row) entity() entity.Branch {
	return entity.Branch{ID: m.ID, Code: m.Code, Name: m.Name, City: m.City, Phone: m.Phone, IsHQ: m.IsHq, IsActive: m.IsActive,
		Address: m.Address, Latitude: m.Latitude, Longitude: m.Longitude, OnlineWarehouse: m.OnlineWarehouse, CreatedAt: m.CreatedAt}
}

func (r *Repository) read(ctx context.Context, tx *gorm.DB) *gorm.DB {
	return scope.Owned(ctx, r.conn(ctx, tx).Table("branches b").
		Select(`b.*, COALESCE(s.origin->>'address_line', '') AS address,
			(s.origin->>'latitude')::float8 AS latitude, (s.origin->>'longitude')::float8 AS longitude,
			COALESCE((SELECT w.name FROM warehouses w WHERE w.branch_id = b.id AND w.is_online), '') AS online_warehouse`).
		Joins("LEFT JOIN branch_shipping s ON s.branch_id = b.id"), "b.id")
}

func (r *Repository) List(ctx context.Context) ([]entity.Branch, error) {
	var rows []row
	if err := r.read(ctx, nil).Order("b.is_hq DESC, b.is_active DESC, lower(b.name)").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.Branch, len(rows))
	for i, m := range rows {
		out[i] = m.entity()
	}
	return out, nil
}

func (r *Repository) Get(ctx context.Context, tx *gorm.DB, id string) (*entity.Branch, error) {
	pick := func(q *gorm.DB) *gorm.DB {
		if id == "" {
			return q.Where("b.is_hq")
		}
		return q.Where("b.id = ?", id)
	}
	if tx != nil {
		var locked struct{ ID string }
		if err := pick(r.conn(ctx, tx).Table("branches b").Select("b.id")).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&locked).Error; err != nil {
			return nil, err
		}
	}
	var m row
	if err := pick(r.read(ctx, tx)).Take(&m).Error; err != nil {
		return nil, err
	}
	b := m.entity()
	return &b, nil
}

func (r *Repository) CodeTaken(ctx context.Context, tx *gorm.DB, code, exceptID string) (bool, error) {
	var taken bool
	err := r.conn(ctx, tx).Raw("SELECT EXISTS (SELECT 1 FROM branches WHERE upper(code) = upper(?) AND id::text <> ?)", code, exceptID).
		Row().Scan(&taken)
	return taken, err
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, b *entity.Branch) error {
	db := r.conn(ctx, tx)
	if err := db.Exec("INSERT INTO branches (id, code, name, city, phone) VALUES (?, ?, ?, ?, ?)",
		b.ID, b.Code, b.Name, b.City, b.Phone).Error; err != nil {
		return err
	}
	// KAS-JKT, or KAS-JKT-2 when somebody already named an account so.
	return db.Exec(`INSERT INTO cash_accounts (id, branch_id, code, name, type, is_system)
SELECT ?, ?, c.code, ?, 'cash', true
FROM generate_series(1, 99) n, LATERAL (SELECT CASE n WHEN 1 THEN 'KAS-' || ? ELSE left('KAS-' || ?, 17) || '-' || n END AS code) c
WHERE NOT EXISTS (SELECT 1 FROM cash_accounts a WHERE upper(a.code) = upper(c.code))
ORDER BY n LIMIT 1`, utils.NewID(), b.ID, "Kas "+b.Name, b.Code, b.Code).Error
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, b *entity.Branch) error {
	return r.conn(ctx, tx).Table("branches").Where("id = ?", b.ID).
		Updates(map[string]any{"code": b.Code, "name": b.Name, "city": b.City, "phone": b.Phone, "updated_at": clock.Now()}).Error
}

func (r *Repository) SetActive(ctx context.Context, tx *gorm.DB, id string, active bool) error {
	return r.conn(ctx, tx).Table("branches").Where("id = ?", id).
		Updates(map[string]any{"is_active": active, "updated_at": clock.Now()}).Error
}

func (r *Repository) Shippers(ctx context.Context, tx *gorm.DB, variantIDs []string) ([]entity.BranchStock, error) {
	// A shopper buys from every branch, whoever is signed in.
	ctx = scope.Everywhere(ctx)
	var rows []row
	if err := r.read(ctx, tx).Where("b.is_active AND EXISTS (SELECT 1 FROM warehouses w WHERE w.branch_id = b.id AND w.is_online)").
		Order("b.is_hq DESC, lower(b.name), b.id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.BranchStock, len(rows))
	at := make(map[string]map[string]int, len(rows))
	for i, m := range rows {
		out[i] = entity.BranchStock{Branch: m.entity(), Available: map[string]int{}}
		at[m.ID] = out[i].Available
	}
	if len(variantIDs) == 0 {
		return out, nil
	}
	var stock []struct {
		VariantID string
		BranchID  string
		Available int
	}
	// variant_branch_stock is a view, not a table (migration 2026122811).
	if err := r.conn(ctx, tx).Raw(`SELECT variant_id, branch_id, floor(on_hand)::int - ceil(reserved)::int AS available
FROM variant_branch_stock WHERE variant_id IN ?`, variantIDs).Scan(&stock).Error; err != nil {
		return nil, err
	}
	for _, s := range stock {
		if m := at[s.BranchID]; m != nil {
			m[s.VariantID] = s.Available
		}
	}
	return out, nil
}

func (r *Repository) Stocked(ctx context.Context, productIDs []string) ([]entity.VariantBranch, error) {
	var out []entity.VariantBranch
	if len(productIDs) == 0 {
		return out, nil
	}
	// variant_branch_stock is a view, not a table (migration 2026122811).
	// OFFSET 0 keeps it per variant; without it the whole view is summed up.
	err := r.db.WithContext(ctx).Raw(`SELECT v.product_id, v.id AS variant_id, s.branch_id
FROM product_variants v
CROSS JOIN LATERAL (SELECT * FROM variant_branch_stock WHERE variant_id = v.id OFFSET 0) s
WHERE v.product_id IN ? AND v.is_active AND floor(s.on_hand) - ceil(s.reserved) > 0`, productIDs).Scan(&out).Error
	return out, err
}

func (r *Repository) HomeOf(ctx context.Context, customerID string) (*float64, *float64, error) {
	var a struct{ Latitude, Longitude *float64 }
	err := r.db.WithContext(ctx).Raw(`SELECT latitude, longitude FROM customer_addresses
WHERE customer_id = ? AND latitude IS NOT NULL ORDER BY is_default DESC, created_at DESC LIMIT 1`, customerID).Scan(&a).Error
	return a.Latitude, a.Longitude, err
}

func (r *Repository) Use(ctx context.Context, tx *gorm.DB, id string) (entity.BranchUse, error) {
	var u entity.BranchUse
	err := r.conn(ctx, tx).Raw(`SELECT
	EXISTS (SELECT 1 FROM stock_balances b JOIN warehouses w ON w.id = b.warehouse_id
		WHERE w.branch_id = @id AND (b.qty_on_hand > 0 OR b.qty_reserved > 0)),
	EXISTS (SELECT 1 FROM orders WHERE branch_id = @id AND status NOT IN ('COMPLETED','CANCELLED','EXPIRED')),
	EXISTS (SELECT 1 FROM delivery_trips WHERE branch_id = @id AND status IN ('assigned','on_road'))`,
		map[string]any{"id": id}).Row().Scan(&u.Stock, &u.Orders, &u.Trips)
	return u, err
}

type shipping struct {
	Origin       []byte
	StoreCourier []byte
	Pickup       []byte
}

func (r *Repository) Shipping(ctx context.Context, id string) (entity.ShippingSettings, error) {
	var out entity.ShippingSettings
	var rows []shipping
	if err := r.db.WithContext(ctx).Table("branch_shipping").Where("branch_id = ?", id).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return out, err
	}
	for _, f := range []struct {
		from []byte
		to   any
	}{{rows[0].Origin, &out.Origin}, {rows[0].StoreCourier, &out.StoreCourier}, {rows[0].Pickup, &out.Pickup}} {
		if err := json.Unmarshal(f.from, f.to); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (r *Repository) SaveShipping(ctx context.Context, id string, s entity.ShippingSettings) error {
	args := []any{id}
	for _, v := range []any{s.Origin, s.StoreCourier, s.Pickup} {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		args = append(args, string(b))
	}
	db := r.db.WithContext(ctx)
	if err := db.Exec(`INSERT INTO branch_shipping (branch_id, origin, store_courier, pickup) VALUES (?, ?::jsonb, ?::jsonb, ?::jsonb)
ON CONFLICT (branch_id) DO UPDATE SET origin = excluded.origin, store_courier = excluded.store_courier, pickup = excluded.pickup,
	updated_at = now()`, args...).Error; err != nil {
		return err
	}
	// Shoppers read a city under each product: the address already says it.
	return db.Exec("UPDATE branches SET city = ? WHERE id = ? AND city = ''", entity.ShortCity(s.Origin.City), id).Error
}
