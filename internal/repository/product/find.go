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
	return p, nil
}
