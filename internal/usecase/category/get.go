package category

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

func (u *Usecase) Get(ctx context.Context, id string) (*entity.Category, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	c, err := u.categories.FindByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read category", err)
	}
	return c, nil
}

func (u *Usecase) GetActiveBySlug(ctx context.Context, slug string) (*entity.Category, error) {
	c, err := u.categories.FindBySlug(ctx, slug)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read category", err)
	}
	if !c.IsActive {
		return nil, errNotFound()
	}
	return c, nil
}
