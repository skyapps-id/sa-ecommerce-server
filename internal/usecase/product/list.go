package product

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
)

func (u *Usecase) List(ctx context.Context, filter entity.ProductFilter) (*entity.ProductListResult, error) {
	if filter.CategoryID != "" && !validID(filter.CategoryID) {
		return nil, invalid("category_id", "must be a uuid")
	}
	for _, s := range filter.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "must be draft, active or archived")
		}
	}
	filter.PublicOnly = false
	return u.list(ctx, filter)
}

func (u *Usecase) PublicList(ctx context.Context, categorySlug string, filter entity.ProductFilter) (*entity.ProductListResult, error) {
	filter.PublicOnly = true
	filter.Statuses = nil
	filter.CategoryID = ""
	if categorySlug != "" {
		c, err := u.categories.FindBySlug(ctx, categorySlug)
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !c.IsActive) {
			return nil, apperror.New(apperror.CategoryNotFound, "category not found")
		}
		if err != nil {
			return nil, internal(ctx, "failed to read category", err)
		}
		filter.CategoryID = c.ID
	}
	return u.list(ctx, filter)
}

func (u *Usecase) list(ctx context.Context, filter entity.ProductFilter) (*entity.ProductListResult, error) {
	filter.Search = strings.TrimSpace(filter.Search)
	if len(filter.Search) > 100 {
		filter.Search = filter.Search[:100]
	}
	switch filter.Sort {
	case entity.SortNewest, entity.SortPriceAsc, entity.SortPriceDesc, entity.SortDiscount:
	default:
		filter.Sort = entity.SortNewest
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.Limit < 1 {
		filter.Limit = 20
	}
	out, err := u.products.FindAll(ctx, filter)
	if err != nil {
		return nil, internal(ctx, "failed to list products", err)
	}
	return out, nil
}
