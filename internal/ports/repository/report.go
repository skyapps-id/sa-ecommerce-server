package repository

import (
	"context"
	"time"

	"sa-ecommerce/server/internal/entity"
)

type ReportRepository interface {
	// SalesByDay adds up sales paid in [from, to) per day in the time zone
	// tz; days without sales are left out.
	SalesByDay(ctx context.Context, from, to time.Time, tz string) ([]entity.SalesDay, error)
	// TopProducts lists the products sold most (by units) in [from, to).
	TopProducts(ctx context.Context, from, to time.Time, limit int) ([]entity.TopProduct, error)
}
