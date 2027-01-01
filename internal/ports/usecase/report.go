package usecase

import (
	"context"
	"time"

	"sa-ecommerce/server/internal/entity"
)

type ReportUsecase interface {
	// Sales reports the last days days of sales, today included (WIB);
	// VALIDATION_FAILED unless days is one of entity.SalesReportDays and the
	// channel is valid.
	Sales(ctx context.Context, days int, channel entity.SalesChannel) (*entity.SalesReport, error)
	// The reports of RFC 0014. A nil date starts at the first of this month or
	// ends today; VALIDATION_FAILED when the period is backwards or too long.
	Profit(ctx context.Context, from, to *time.Time) (*entity.ProfitReport, error)
	Purchases(ctx context.Context, from, to *time.Time) (*entity.PurchaseReport, error)
	GatewayFees(ctx context.Context, from, to *time.Time) (*entity.GatewayFeeReport, error)
	// Table is one page of a report that is one table; NOT_FOUND for an unknown code.
	Table(ctx context.Context, code string, from, to *time.Time, group string, channel entity.SalesChannel, page int, all bool) (*entity.TableReport, error)
	// StockValue and PayableAging are as of now.
	StockValue(ctx context.Context) (*entity.StockValueReport, error)
	PayableAging(ctx context.Context) (*entity.PayableAgingReport, error)
}
