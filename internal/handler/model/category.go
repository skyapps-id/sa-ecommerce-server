package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/response"
)

type CategoryRequest struct {
	ParentID *string `json:"parent_id" validate:"omitempty,uuid"`
	Name     string  `json:"name" validate:"required,max=100"`
	// Slug is generated from the name when empty.
	Slug string `json:"slug" validate:"omitempty,max=120"`
	// IsActive defaults to true.
	IsActive  *bool `json:"is_active"`
	SortOrder int   `json:"sort_order"`
}

type CategoryResponse struct {
	ID        string  `json:"id"`
	ParentID  *string `json:"parent_id"`
	Name      string  `json:"name"`
	Slug      string  `json:"slug"`
	IsActive  bool    `json:"is_active"`
	SortOrder int     `json:"sort_order"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

func ToCategoryResponse(c *entity.Category) CategoryResponse {
	if c == nil {
		return CategoryResponse{}
	}
	return CategoryResponse{
		ID:        c.ID,
		ParentID:  c.ParentID,
		Name:      c.Name,
		Slug:      c.Slug,
		IsActive:  c.IsActive,
		SortOrder: c.SortOrder,
		CreatedAt: c.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: c.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

type CategoryListResponse struct {
	List       []CategoryResponse             `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToCategoryListResponse(r *entity.CategoryListResult, page, limit int) CategoryListResponse {
	out := CategoryListResponse{
		List:       make([]CategoryResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore),
	}
	for i := range r.Items {
		out.List[i] = ToCategoryResponse(&r.Items[i])
	}
	return out
}
