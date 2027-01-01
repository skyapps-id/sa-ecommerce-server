package product

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

// SlugTaken reports whether another product uses slug in any language.
func (r *Repository) SlugTaken(ctx context.Context, tx *gorm.DB, slug, exceptID string) (bool, error) {
	cond, args := model.AnySlug("", slug)
	query := tx.WithContext(ctx).Model(&model.Product{}).Where(cond, args...)
	if exceptID != "" {
		query = query.Where("id <> ?", exceptID)
	}
	var n int64
	if err := query.Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, p *entity.Product) error {
	p.ID = utils.NewID()
	db := tx.WithContext(ctx)
	if err := db.Create(model.ToProductModel(p)).Error; err != nil {
		return err
	}
	return replaceSpecs(db, p.ID, p.Specs)
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, p *entity.Product) error {
	db := tx.WithContext(ctx)
	if err := db.
		Model(&model.Product{}).
		Where("id = ?", p.ID).
		Updates(map[string]any{
			"category_id":    p.CategoryID,
			"name":           p.Name,
			"slug":           p.Slug,
			"description":    p.Description,
			"status":         string(p.Status),
			"option_names":   model.JSONStrings(p.OptionNames),
			"translations":   model.ProductTranslations(p.Translations),
			"shop_links":     model.JSONStringMap(p.ShopLinks),
			"shop_only":      p.ShopOnly,
			"cost_method":    string(p.CostMethod),
			"is_lot_tracked": p.IsLotTracked,
			"min_stock_qty":  p.MinStockQty,
			"updated_at":     clock.Now(),
		}).Error; err != nil {
		return err
	}
	return replaceSpecs(db, p.ID, p.Specs)
}

func (r *Repository) SetShopOnly(ctx context.Context, tx *gorm.DB, ids []string, shopOnly bool) ([]string, error) {
	db := tx.WithContext(ctx)
	skipped := []string{}
	if shopOnly {
		// Locked, so that no link is taken away in between.
		if err := db.Raw(`SELECT id FROM products WHERE id IN ? ORDER BY id FOR UPDATE`, ids).Scan(&[]string{}).Error; err != nil {
			return nil, err
		}
		if err := db.Raw(`SELECT id FROM products WHERE id IN ? AND shop_links = '{}' ORDER BY id`, ids).Scan(&skipped).Error; err != nil {
			return nil, err
		}
	}
	return skipped, db.Exec(`
UPDATE products SET shop_only = ?, updated_at = now()
WHERE id IN ? AND shop_only <> ? AND (NOT ? OR shop_links <> '{}')`, shopOnly, ids, shopOnly, shopOnly).Error
}

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, id string) error {
	return tx.WithContext(ctx).Where("id = ?", id).Delete(&model.Product{}).Error
}

func (r *Repository) SKUsTaken(ctx context.Context, tx *gorm.DB, skus []string, exceptIDs []string) ([]string, error) {
	if len(skus) == 0 {
		return nil, nil
	}
	query := tx.WithContext(ctx).Model(&model.ProductVariant{}).Where("sku IN ?", skus)
	if len(exceptIDs) > 0 {
		query = query.Where("id NOT IN ?", exceptIDs)
	}
	var taken []string
	if err := query.Pluck("sku", &taken).Error; err != nil {
		return nil, err
	}
	return taken, nil
}

func (r *Repository) BarcodesTaken(ctx context.Context, tx *gorm.DB, barcodes []string, exceptIDs []string) ([]string, error) {
	if len(barcodes) == 0 {
		return nil, nil
	}
	query := tx.WithContext(ctx).Model(&model.ProductVariant{}).Where("barcode IN ?", barcodes)
	if len(exceptIDs) > 0 {
		query = query.Where("id NOT IN ?", exceptIDs)
	}
	var taken []string
	if err := query.Pluck("barcode", &taken).Error; err != nil {
		return nil, err
	}
	return taken, nil
}

func (r *Repository) CreateVariant(ctx context.Context, tx *gorm.DB, v *entity.ProductVariant) error {
	v.ID = utils.NewID()
	if v.UnitID == "" {
		id, err := baseUnit(tx.WithContext(ctx))
		if err != nil {
			return err
		}
		v.UnitID = id
	}
	return tx.WithContext(ctx).Create(model.ToProductVariantModel(v)).Error
}

func (r *Repository) UpdateVariant(ctx context.Context, tx *gorm.DB, v *entity.ProductVariant) error {
	return tx.WithContext(ctx).
		Model(&model.ProductVariant{}).
		Where("id = ?", v.ID).
		Updates(map[string]any{
			"sku":              v.SKU,
			"barcode":          model.OptionalText(v.Barcode),
			"options":          model.JSONStringMap(v.Options),
			"price":            v.Price,
			"compare_at_price": v.CompareAtPrice,
			"weight_gram":      v.WeightGram,
			"is_active":        v.IsActive,
			"sort_order":       v.SortOrder,
			"uom_id":           v.UnitID,
			"updated_at":       clock.Now(),
		}).Error
}

func (r *Repository) DeleteVariants(ctx context.Context, tx *gorm.DB, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return tx.WithContext(ctx).Where("id IN ?", ids).Delete(&model.ProductVariant{}).Error
}

func (r *Repository) ReplaceImages(ctx context.Context, tx *gorm.DB, productID string, images []entity.ProductImage) error {
	db := tx.WithContext(ctx)
	if err := db.Where("product_id = ?", productID).Delete(&model.ProductImage{}).Error; err != nil {
		return err
	}
	if len(images) == 0 {
		return nil
	}
	rows := make([]model.ProductImage, len(images))
	for i, img := range images {
		rows[i] = model.ProductImage{
			ID: utils.NewID(), ProductID: productID, URL: img.URL, Alt: img.Alt, SortOrder: i,
		}
	}
	return db.Create(&rows).Error
}
