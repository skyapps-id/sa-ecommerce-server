package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

type CategoryUsecase interface {
	List(ctx context.Context, filter entity.CategoryFilter) (*entity.CategoryListResult, error)
	Get(ctx context.Context, id string) (*entity.Category, error)
	// GetActiveBySlug answers CATEGORY_NOT_FOUND for an inactive category.
	GetActiveBySlug(ctx context.Context, slug string) (*entity.Category, error)
	Create(ctx context.Context, in entity.Category) (*entity.Category, error)
	Update(ctx context.Context, in entity.Category) (*entity.Category, error)
	// ImportTemplate and Import are RFC 0024; without commit nothing is saved.
	ImportTemplate() entity.ImportTemplate
	Import(ctx context.Context, data []byte, commit bool) (*entity.ImportResult, error)
	Delete(ctx context.Context, id string) error
}
