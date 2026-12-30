package product

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Product, error) {
	return r.find(r.conn(ctx, tx), "id = ?", id)
}

// FindBySlug matches the slug in any language.
func (r *Repository) FindBySlug(ctx context.Context, slug string) (*entity.Product, error) {
	cond, args := model.AnySlug("", slug)
	return r.find(r.db.WithContext(ctx), cond, args...)
}

func (r *Repository) find(db *gorm.DB, cond string, args ...any) (*entity.Product, error) {
	var m model.Product
	if err := db.Where(cond, args...).Take(&m).Error; err != nil {
		return nil, err
	}
	p := m.ToEntity()

	var cat model.Category
	if err := db.Where("id = ?", p.CategoryID).Take(&cat).Error; err != nil {
		return nil, err
	}
	p.Category = &entity.CategoryRef{
		ID: cat.ID, Name: cat.Name, Slug: cat.Slug, IsActive: cat.IsActive,
		Translations: map[string]entity.CategoryTranslation(cat.Translations),
	}

	var variants []model.ProductVariant
	if err := db.Where("product_id = ?", p.ID).
		Order("sort_order, created_at, id").
		Find(&variants).Error; err != nil {
		return nil, err
	}
	p.Variants = make([]entity.ProductVariant, len(variants))
	for i := range variants {
		p.Variants[i] = variants[i].ToEntity()
	}
	if err := attachFlash(db, p.Variants); err != nil {
		return nil, err
	}
	if err := attachStock(db, p.Variants); err != nil {
		return nil, err
	}
	moved, err := hasMovements(db, p.ID)
	if err != nil {
		return nil, err
	}
	p.HasMovements = moved

	var rating model.RatingRow
	if err := db.Raw(`SELECT star1, star2, star3, star4, star5 FROM product_rating_totals WHERE product_id = ?`, p.ID).
		Scan(&rating).Error; err != nil {
		return nil, err
	}
	p.Rating = rating.ToEntity()

	var images []model.ProductImage
	if err := db.Where("product_id = ?", p.ID).
		Order("sort_order, id").
		Find(&images).Error; err != nil {
		return nil, err
	}
	p.Images = make([]entity.ProductImage, len(images))
	for i := range images {
		p.Images[i] = images[i].ToEntity()
	}
	if p.Specs, err = findSpecs(db, p.ID); err != nil {
		return nil, err
	}
	return p, nil
}

// attachFlash sets each variant's live flash offer (RFC 0009 §2).
func attachFlash(db *gorm.DB, variants []entity.ProductVariant) error {
	if len(variants) == 0 {
		return nil
	}
	ids := make([]string, len(variants))
	for i, v := range variants {
		ids[i] = v.ID
	}
	var rows []struct {
		VariantID string
		model.FlashOfferRow
	}
	q := `SELECT v.id AS variant_id, ` + model.FlashOfferColumns + `
FROM product_variants v` + model.LiveFlashJoin + `
WHERE v.id IN ? AND fl.flash_item_id IS NOT NULL`
	if err := db.Raw(q, ids).Scan(&rows).Error; err != nil {
		return err
	}
	offers := make(map[string]*entity.FlashOffer, len(rows))
	for _, r := range rows {
		offers[r.VariantID] = r.FlashOfferRow.ToEntity()
	}
	for i := range variants {
		variants[i].Flash = offers[variants[i].ID]
	}
	return nil
}
