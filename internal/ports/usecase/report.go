package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

type ReportUsecase interface {
	// Sales reports the last days days of sales, today included (WIB);
	// VALIDATION_FAILED unless days is one of entity.SalesReportDays.
	Sales(ctx context.Context, days int) (*entity.SalesReport, error)
}
