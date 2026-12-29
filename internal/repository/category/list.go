package category

import (
	"context"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

// FindAll fetches limit+1 rows to report HasMore without a total count.
func (r *Repository) FindAll(ctx context.Context, f entity.CategoryFilter) (*entity.CategoryListResult, error) {
	query := r.db.WithContext(ctx).Model(&model.Category{})
	if f.Search != "" {
		cond, args := model.AnyName("", "%"+f.Search+"%")
		query = query.Where(cond, args...)
	}
	switch {
	case f.ParentID != nil:
		query = query.Where("parent_id = ?", *f.ParentID)
	case f.TopLevel:
		query = query.Where("parent_id IS NULL")
	}
	if f.IsActive != nil {
		query = query.Where("is_active = ?", *f.IsActive)
	}

	var rows []model.Category
	if err := query.
		Order("sort_order, name, id").
		Offset((f.Page - 1) * f.Limit).
		Limit(f.Limit + 1).
		Find(&rows).Error; err != nil {
		return nil, err
	}

	hasMore := len(rows) > f.Limit
	if hasMore {
		rows = rows[:f.Limit]
	}
	out := &entity.CategoryListResult{Items: make([]entity.Category, len(rows)), HasMore: hasMore}
	for i := range rows {
		out.Items[i] = *rows[i].ToEntity()
	}
	if err := attachSpecs(r.db.WithContext(ctx), out.Items); err != nil {
		return nil, err
	}
	return out, nil
}
