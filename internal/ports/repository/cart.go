package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

type CartRepository interface {
	// FindGuest returns the live guest cart with tokenHash, or ErrRecordNotFound.
	FindGuest(ctx context.Context, tx *gorm.DB, tokenHash string, now time.Time) (*entity.Cart, error)
	// FindByCustomer returns the customer's cart, or ErrRecordNotFound.
	FindByCustomer(ctx context.Context, tx *gorm.DB, customerID string) (*entity.Cart, error)
	// CreateGuest assigns c.ID.
	CreateGuest(ctx context.Context, tx *gorm.DB, c *entity.Cart) error
	// EnsureCustomer returns the customer's cart, creating it if needed; safe
	// against two requests creating it at once.
	EnsureCustomer(ctx context.Context, tx *gorm.DB, customerID string) (*entity.Cart, error)
	// Lock serializes changes to one cart until tx ends.
	Lock(ctx context.Context, tx *gorm.DB, id string) error
	// Touch marks a change, moving a guest cart's expiry to expiresAt (nil keeps none).
	Touch(ctx context.Context, tx *gorm.DB, id string, expiresAt *time.Time) error
	Delete(ctx context.Context, tx *gorm.DB, id string) error

	// Lines loads the items with their catalog data, newest first.
	Lines(ctx context.Context, tx *gorm.DB, cartID string) ([]entity.CartLine, error)
	// CatalogLine is the catalog data of one variant, as a line without an
	// item; ErrRecordNotFound when the variant does not exist. customerID
	// (empty for a guest) counts what they bought under a flash offer.
	CatalogLine(ctx context.Context, tx *gorm.DB, variantID, customerID string) (*entity.CartLine, error)
	// SetQuantity creates or updates the item (quantity 1..99).
	SetQuantity(ctx context.Context, tx *gorm.DB, cartID, variantID string, quantity int) error
	// SetNote replaces the item's note; empty removes it. No item, no note.
	SetNote(ctx context.Context, tx *gorm.DB, cartID, variantID, note string) error
	RemoveItem(ctx context.Context, tx *gorm.DB, cartID, variantID string) error
}
