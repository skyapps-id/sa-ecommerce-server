package region

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

var _ repository.RegionRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Children(ctx context.Context, parentCode string) ([]entity.Region, error) {
	q := r.db.WithContext(ctx)
	if parentCode == "" {
		q = q.Where("parent_code IS NULL")
	} else {
		q = q.Where("parent_code = ?", parentCode)
	}
	var rows []model.Region
	if err := q.Order("name, code").Find(&rows).Error; err != nil {
		return nil, err
	}
	return toEntities(rows), nil
}

func (r *Repository) FindMany(ctx context.Context, codes []string) ([]entity.Region, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	var rows []model.Region
	if err := r.db.WithContext(ctx).Where("code IN ?", codes).Find(&rows).Error; err != nil {
		return nil, err
	}
	return toEntities(rows), nil
}

func toEntities(rows []model.Region) []entity.Region {
	out := make([]entity.Region, len(rows))
	for i := range rows {
		out[i] = rows[i].ToEntity()
	}
	return out
}
