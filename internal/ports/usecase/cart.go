package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// CartOwner says whose cart a request means: a guest's token, a signed-in
// customer, or both (right after sign-in, when the guest cart is merged).
type CartOwner struct {
	Token      string
	CustomerID string
}

type CartUsecase interface {
	// Get never creates a cart; a signed-in customer's guest cart is merged.
	Get(ctx context.Context, owner CartOwner) (*entity.CartView, error)
	// AddItem adds quantity to what the cart already holds of the variant.
	AddItem(ctx context.Context, owner CartOwner, variantID string, quantity int) (*entity.CartView, error)
	// SetItem sets the quantity; 0 removes the item.
	SetItem(ctx context.Context, owner CartOwner, variantID string, quantity int) (*entity.CartView, error)
	// SetNote sets what the shopper asks of an item in the cart; empty removes it.
	SetNote(ctx context.Context, owner CartOwner, variantID, note string) (*entity.CartView, error)
}
