package cart

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.CartRepository = (*Repository)(nil)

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

func (r *Repository) FindGuest(ctx context.Context, tx *gorm.DB, tokenHash string, now time.Time) (*entity.Cart, error) {
	var m model.Cart
	if err := r.conn(tx).WithContext(ctx).
		Where("token_hash = ? AND expires_at > ?", tokenHash, now).
		Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) FindByCustomer(ctx context.Context, tx *gorm.DB, customerID string) (*entity.Cart, error) {
	var m model.Cart
	if err := r.conn(tx).WithContext(ctx).
		Where("customer_id = ?", customerID).
		Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) CreateGuest(ctx context.Context, tx *gorm.DB, c *entity.Cart) error {
	c.ID = utils.NewID()
	m := &model.Cart{ID: c.ID, TokenHash: c.TokenHash, ExpiresAt: c.ExpiresAt}
	if err := r.conn(tx).WithContext(ctx).Create(m).Error; err != nil {
		return err
	}
	c.CreatedAt, c.UpdatedAt = m.CreatedAt, m.UpdatedAt
	return nil
}

func (r *Repository) EnsureCustomer(ctx context.Context, tx *gorm.DB, customerID string) (*entity.Cart, error) {
	db := r.conn(tx).WithContext(ctx)
	// ON CONFLICT: a parallel request may have just created it.
	if err := db.Exec(`
INSERT INTO carts (id, customer_id) VALUES (?, ?)
ON CONFLICT (customer_id) WHERE customer_id IS NOT NULL DO NOTHING`,
		utils.NewID(), customerID).Error; err != nil {
		return nil, err
	}
	return r.FindByCustomer(ctx, tx, customerID)
}

func (r *Repository) Lock(ctx context.Context, tx *gorm.DB, id string) error {
	var m model.Cart
	return tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").Where("id = ?", id).Take(&m).Error
}

func (r *Repository) Touch(ctx context.Context, tx *gorm.DB, id string, expiresAt *time.Time) error {
	return r.conn(tx).WithContext(ctx).Model(&model.Cart{}).Where("id = ?", id).
		Updates(map[string]any{"expires_at": expiresAt, "updated_at": gorm.Expr("now()")}).Error
}

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, id string) error {
	return r.conn(tx).WithContext(ctx).Where("id = ?", id).Delete(&model.Cart{}).Error
}

// catalog selects a variant with what the cart needs of its product.
const catalog = `
SELECT %s
       v.id AS variant_id, v.product_id, v.sku, v.options, v.price, v.compare_at_price,
       v.weight_gram, COALESCE((SELECT floor(os.on_hand)::int FROM variant_online_stock os WHERE os.variant_id = v.id), 0) AS stock_on_hand,
       COALESCE((SELECT ceil(os.reserved)::int FROM variant_online_stock os WHERE os.variant_id = v.id), 0) AS stock_reserved, v.is_active AS variant_active,
       p.name AS product_name, p.slug AS product_slug, p.status AS product_status,
       p.option_names, p.translations, c.is_active AS category_active,
       (SELECT i.url FROM product_images i WHERE i.product_id = p.id
        ORDER BY i.sort_order, i.id LIMIT 1) AS image_url,
       ` + model.FlashOfferColumns + `, %s
FROM %s
JOIN products p ON p.id = v.product_id
JOIN categories c ON c.id = p.category_id
` + model.LiveFlashJoin + `
`

func (r *Repository) Lines(ctx context.Context, tx *gorm.DB, cartID string) ([]entity.CartLine, error) {
	var rows []model.CartLine
	q := fmt.Sprintf(catalog,
		"ci.id AS item_id, ci.cart_id, ci.quantity, ci.created_at AS item_created_at, COALESCE(n.note, '') AS note,",
		model.FlashBoughtBy("(SELECT customer_id FROM carts WHERE id = ci.cart_id)"),
		"cart_items ci LEFT JOIN cart_item_notes n ON n.cart_item_id = ci.id JOIN product_variants v ON v.id = ci.variant_id") +
		"WHERE ci.cart_id = ? ORDER BY ci.created_at DESC, ci.id DESC"
	if err := r.conn(tx).WithContext(ctx).Raw(q, cartID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]entity.CartLine, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
	}
	return out, nil
}

func (r *Repository) CatalogLine(ctx context.Context, tx *gorm.DB, variantID, customerID string) (*entity.CartLine, error) {
	var rows []model.CartLine
	q := fmt.Sprintf(catalog, "", model.FlashBoughtBy("NULLIF(?, '')::uuid"), "product_variants v") + "WHERE v.id = ?"
	if err := r.conn(tx).WithContext(ctx).Raw(q, customerID, variantID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	l := rows[0].ToEntity()
	return &l, nil
}

func (r *Repository) SetQuantity(ctx context.Context, tx *gorm.DB, cartID, variantID string, quantity int) error {
	return r.conn(tx).WithContext(ctx).Exec(`
INSERT INTO cart_items (id, cart_id, variant_id, quantity) VALUES (?, ?, ?, ?)
ON CONFLICT (cart_id, variant_id) DO UPDATE SET quantity = EXCLUDED.quantity, updated_at = now()`,
		utils.NewID(), cartID, variantID, quantity).Error
}

func (r *Repository) SetNote(ctx context.Context, tx *gorm.DB, cartID, variantID, note string) error {
	db := r.conn(tx).WithContext(ctx)
	if note == "" {
		return db.Exec(`DELETE FROM cart_item_notes n USING cart_items ci
WHERE ci.id = n.cart_item_id AND ci.cart_id = ? AND ci.variant_id = ?`, cartID, variantID).Error
	}
	return db.Exec(`
INSERT INTO cart_item_notes (cart_item_id, note)
SELECT id, ? FROM cart_items WHERE cart_id = ? AND variant_id = ?
ON CONFLICT (cart_item_id) DO UPDATE SET note = EXCLUDED.note`, note, cartID, variantID).Error
}

func (r *Repository) RemoveItem(ctx context.Context, tx *gorm.DB, cartID, variantID string) error {
	return r.conn(tx).WithContext(ctx).
		Exec(`DELETE FROM cart_items WHERE cart_id = ? AND variant_id = ?`, cartID, variantID).Error
}
