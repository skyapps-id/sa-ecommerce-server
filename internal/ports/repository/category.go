package repository

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

type CategoryRepository interface {
	FindAll(ctx context.Context, filter entity.CategoryFilter) (*entity.CategoryListResult, error)
	FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Category, error)
	FindBySlug(ctx context.Context, slug string) (*entity.Category, error)
	SlugTaken(ctx context.Context, tx *gorm.DB, slug, exceptID string) (bool, error)
	HasChildren(ctx context.Context, tx *gorm.DB, id string) (bool, error)
	// Create assigns c.ID (UUIDv7); it and Update save the specification rows.
	Create(ctx context.Context, tx *gorm.DB, c *entity.Category) error
	Update(ctx context.Context, tx *gorm.DB, c *entity.Category) error
	Delete(ctx context.Context, tx *gorm.DB, id string) error
}
