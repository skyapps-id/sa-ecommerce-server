package order

import (
	"context"
	"encoding/json"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

// snapshotContent is the JSON the view product_contents builds.
type snapshotContent struct {
	Name         string                               `json:"name"`
	Slug         string                               `json:"slug"`
	Description  string                               `json:"description"`
	OptionNames  []string                             `json:"option_names"`
	Translations map[string]entity.ProductTranslation `json:"translations"`
	Category     struct {
		Name         string                                `json:"name"`
		Translations map[string]entity.CategoryTranslation `json:"translations"`
	} `json:"category"`
	Images []struct {
		URL string `json:"url"`
		Alt string `json:"alt"`
	} `json:"images"`
	// Specs is missing for a product without specifications.
	Specs []entity.Spec `json:"specs"`
}

// saveSnapshots keeps what the product pages of the order's items show now.
// The content is read once, so an edit meanwhile cannot split it from its row,
// and products go in id order, so two orders cannot wait for each other.
func saveSnapshots(db *gorm.DB, items []entity.OrderItem) error {
	productIDs := make([]string, len(items))
	for i, it := range items {
		productIDs[i] = it.ProductID
	}
	var contents []struct {
		ProductID string
		Content   string
	}
	// product_contents is a view, not a table (migrations 2026122914 and 2026122915).
	if err := db.Raw(`SELECT product_id, content::text AS content FROM product_contents
WHERE product_id IN ? ORDER BY product_id`, productIDs).Scan(&contents).Error; err != nil {
		return err
	}
	snapshots := make(map[string]string, len(contents))
	for _, c := range contents {
		// An order of the unchanged product already saved it: nothing is written.
		if err := db.Exec(`INSERT INTO product_snapshots (id, product_id, content) VALUES (?, ?, CAST(? AS jsonb))
ON CONFLICT (product_id, content_hash) DO NOTHING`, utils.NewID(), c.ProductID, c.Content).Error; err != nil {
			return err
		}
		var id string
		if err := db.Raw(`SELECT id FROM product_snapshots
WHERE product_id = ? AND content_hash = md5(CAST(CAST(? AS jsonb) AS text))`, c.ProductID, c.Content).
			Row().Scan(&id); err != nil {
			return err
		}
		snapshots[c.ProductID] = id
	}
	rows := make([]model.OrderItemSnapshot, len(items))
	for i, it := range items {
		rows[i] = model.OrderItemSnapshot{OrderItemID: it.ID, SnapshotID: snapshots[it.ProductID],
			Options: model.JSONStringMap(it.Options), CompareAtPrice: it.CompareAtPrice}
	}
	return db.Create(&rows).Error
}

func (r *Repository) ItemSnapshot(ctx context.Context, orderItemID string) (*entity.ProductSnapshot, error) {
	var row struct {
		Content        string
		Options        model.JSONStringMap
		CompareAtPrice *decimal.Decimal
	}
	if err := r.db.WithContext(ctx).Raw(`
SELECT s.content::text AS content, i.options, i.compare_at_price
FROM order_item_snapshots i JOIN product_snapshots s ON s.id = i.snapshot_id
WHERE i.order_item_id = ?`, orderItemID).Scan(&row).Error; err != nil {
		return nil, err
	}
	if row.Content == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var c snapshotContent
	if err := json.Unmarshal([]byte(row.Content), &c); err != nil {
		return nil, err
	}
	p := entity.Product{Name: c.Name, Slug: c.Slug, Description: c.Description, OptionNames: c.OptionNames,
		Translations: c.Translations, Specs: c.Specs,
		Category: &entity.CategoryRef{Name: c.Category.Name, Translations: c.Category.Translations},
		Variants: []entity.ProductVariant{{Options: row.Options}},
		Images:   make([]entity.ProductImage, len(c.Images))}
	for i, img := range c.Images {
		p.Images[i] = entity.ProductImage{URL: img.URL, Alt: img.Alt, SortOrder: i}
	}
	return &entity.ProductSnapshot{Product: p, CompareAtPrice: row.CompareAtPrice}, nil
}
