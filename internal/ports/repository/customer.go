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
	// Pick finds customers by name, phone or email for a store sale, by name.
	Pick(ctx context.Context, search string, page, limit int) (rows []entity.CustomerBalance, hasMore bool, err error)
	// Balance reads a customer with their debt; lock holds them until commit.
	Balance(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.CustomerBalance, error)
	// Same is another customer with this email or phone, however it is written.
	Same(ctx context.Context, tx *gorm.DB, email, phone, exceptID string) (*entity.Customer, error)
	// Create assigns c.ID (UUIDv7).
	Create(ctx context.Context, tx *gorm.DB, c *entity.Customer) error
	// Update saves all that staff may change.
	Update(ctx context.Context, tx *gorm.DB, c *entity.Customer) error
}

type LoyaltyRepository interface {
	// AddPoints records what an order earned and adds it to the customer's
	// year; an order that already earned changes nothing.
	AddPoints(ctx context.Context, tx *gorm.DB, e entity.PointEntry) error
	// SalePoints is what a store sale has earned so far.
	SalePoints(ctx context.Context, tx *gorm.DB, saleID string) (entity.SalePoints, error)
	// AddSalePoints records a change of a store sale's points.
	AddSalePoints(ctx context.Context, tx *gorm.DB, e entity.PointEntry) error
	// Points is 0 for a year without any.
	Points(ctx context.Context, customerID string, year int) (int, error)
}
