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
