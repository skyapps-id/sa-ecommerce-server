package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// BranchUsecase keeps the branches (RFC 0027 §5).
type BranchUsecase interface {
	List(ctx context.Context) ([]entity.Branch, error)
	Get(ctx context.Context, id string) (*entity.Branch, error)
	// Save creates (id "") or updates code, name, city and phone. A new branch
	// is off until it can ship.
	Save(ctx context.Context, id string, in entity.Branch) (*entity.Branch, error)
	SetActive(ctx context.Context, id string, active bool) (*entity.Branch, error)
	// Places are what shoppers call the branches that have the products to sell,
	// by product id and by variant id, the nearest to the customer's main address
	// first. It is nil while the store ships from one branch: there is nothing
	// to tell then.
	Places(ctx context.Context, customerID string, productIDs []string) (map[string][]string, error)
	// AllPlaces are the places a shopper can choose from, by name; none while
	// there is only one.
	AllPlaces(ctx context.Context) ([]string, error)
}
