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
	// Translations by language other than id, e.g. {"en": {...}}; an empty
	// name removes the translation.
	Translations map[string]CategoryTranslationRequest `json:"translations"`
	// Specs are the specification rows to fill in for its products.
	Specs []CategorySpecRequest `json:"specs"`
}

type CategoryTranslationRequest struct {
	Name string `json:"name" validate:"max=100"`
	// Slug is generated from the name when empty.
	Slug string `json:"slug" validate:"max=120"`
}

func (r CategoryRequest) SpecsEntity() []entity.Spec { return categorySpecs(r.Specs) }

func (r CategoryRequest) TranslationsEntity() map[string]entity.CategoryTranslation {
	out := make(map[string]entity.CategoryTranslation, len(r.Translations))
	for loc, t := range r.Translations {
		out[loc] = entity.CategoryTranslation{Name: t.Name, Slug: t.Slug}
	}
	return out
}

type CategoryTranslationResponse struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type CategoryResponse struct {
	ID        string  `json:"id"`
	ParentID  *string `json:"parent_id"`
	Name      string  `json:"name"`
	Slug      string  `json:"slug"`
	IsActive  bool    `json:"is_active"`
	SortOrder int     `json:"sort_order"`
	// Translations always has an object; missing languages fall back to id.
	Translations map[string]CategoryTranslationResponse `json:"translations"`
	// Specs is empty for a category that uses its parent's.
	Specs     []CategorySpecResponse `json:"specs"`
	CreatedAt string                 `json:"created_at"`
	UpdatedAt string                 `json:"updated_at"`
}

func ToCategoryResponse(c *entity.Category) CategoryResponse {
	if c == nil {
		return CategoryResponse{}
	}
	return CategoryResponse{
		ID:           c.ID,
		ParentID:     c.ParentID,
		Name:         c.Name,
		Slug:         c.Slug,
		IsActive:     c.IsActive,
		SortOrder:    c.SortOrder,
		Translations: categoryTranslations(c.Translations),
		Specs:        toCategorySpecs(c.Specs),
		CreatedAt:    c.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:    c.UpdatedAt.UTC().Format(time.RFC3339),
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

func categoryTranslations(m map[string]entity.CategoryTranslation) map[string]CategoryTranslationResponse {
	out := make(map[string]CategoryTranslationResponse, len(m))
	for loc, t := range m {
		out[loc] = CategoryTranslationResponse{Name: t.Name, Slug: t.Slug}
	}
	return out
}

// Storefront

// PublicCategoryResponse is a category in the requested language. Slugs maps
// every language to the slug, for language links and hreflang.
type PublicCategoryResponse struct {
	ID        string            `json:"id"`
	ParentID  *string           `json:"parent_id"`
	Name      string            `json:"name"`
	Slug      string            `json:"slug"`
	Slugs     map[string]string `json:"slugs"`
	SortOrder int               `json:"sort_order"`
	UpdatedAt string            `json:"updated_at"`
}

func ToPublicCategoryResponse(c *entity.Category, loc string) PublicCategoryResponse {
	l := c.Localized(loc)
	return PublicCategoryResponse{
		ID:        c.ID,
		ParentID:  c.ParentID,
		Name:      l.Name,
		Slug:      l.Slug,
		Slugs:     c.Slugs(),
		SortOrder: c.SortOrder,
		UpdatedAt: c.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

type PublicCategoryListResponse struct {
	List       []PublicCategoryResponse       `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToPublicCategoryListResponse(r *entity.CategoryListResult, page, limit int, loc string) PublicCategoryListResponse {
	out := PublicCategoryListResponse{
		List:       make([]PublicCategoryResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore),
	}
	for i := range r.Items {
		out.List[i] = ToPublicCategoryResponse(&r.Items[i], loc)
	}
	return out
}
