package entity

import "time"

// Category groups products in the storefront; ParentID nil is a top-level category.
type Category struct {
	ID        string
	ParentID  *string
	Name      string
	Slug      string
	IsActive  bool
	SortOrder int
	// Translations by language other than the default (RFC 0005).
	Translations map[string]CategoryTranslation
	// Specs are the rows to fill in for its products (see Spec); a category
	// without any uses its parent's. Not loaded by slug.
	Specs     []Spec
	CreatedAt time.Time
	UpdatedAt time.Time
}

type CategoryFilter struct {
	Search   string
	ParentID *string
	// TopLevel lists only categories without a parent; ignored when ParentID is set.
	TopLevel bool
	IsActive *bool
	Page     int
	Limit    int
}

type CategoryListResult struct {
	Items   []Category
	HasMore bool
}
