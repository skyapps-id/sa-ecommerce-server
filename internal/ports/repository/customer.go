package repository

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// CustomerDirectory is how the admin reads customers.
type CustomerDirectory interface {
	FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Customer, error)
	// ListAdmin is newest first. Points are those of year; ranges keeps
	// customers whose points fall in any of them, empty keeps all.
	ListAdmin(ctx context.Context, f entity.CustomerFilter, year int, ranges []entity.PointRange) (rows []entity.CustomerRow, hasMore bool, err error)
	Stats(ctx context.Context, id string) (*entity.CustomerStats, error)
}

type LoyaltyRepository interface {
	// AddPoints records what an order earned and adds it to the customer's
	// year; an order that already earned changes nothing.
	AddPoints(ctx context.Context, tx *gorm.DB, e entity.PointEntry) error
	// Points is 0 for a year without any.
	Points(ctx context.Context, customerID string, year int) (int, error)
}
