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
	// Profit adds up a period's profit and loss, without OutputTax.
	Profit(ctx context.Context, p entity.Period) (*entity.ProfitFigures, error)
	StockValue(ctx context.Context) (*entity.StockValueReport, error)
	// Purchases lists at most limit suppliers.
	Purchases(ctx context.Context, p entity.Period, limit int) (*entity.PurchaseReport, error)
	PayableAging(ctx context.Context, today time.Time) ([]entity.SupplierDebt, error)
	// Table runs a report that is one table; nil when the code is unknown.
	Table(ctx context.Context, code string, q entity.TableQuery) (*entity.TableReport, error)
	// GatewayFees shares each payout's fee over its channels, unrounded.
	GatewayFees(ctx context.Context, p entity.Period) ([]entity.ChannelFees, error)
}
