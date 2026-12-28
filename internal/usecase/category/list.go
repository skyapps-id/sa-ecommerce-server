package category

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

func (u *Usecase) List(ctx context.Context, filter entity.CategoryFilter) (*entity.CategoryListResult, error) {
	if filter.ParentID != nil && !validID(*filter.ParentID) {
		return nil, invalid("parent_id", "must be a uuid")
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.Limit < 1 {
		filter.Limit = 20
	}
	out, err := u.categories.FindAll(ctx, filter)
	if err != nil {
		return nil, internal(ctx, "failed to list categories", err)
	}
	return out, nil
}
