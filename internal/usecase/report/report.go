// Package report builds the dashboard's sales figures and the reports of RFC 0014.
package report

import (
	"context"
	"slices"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.ReportUsecase = (*Usecase)(nil)

// timeZone is the store's day: sales count on the day they were paid in WIB.
const timeZone = "Asia/Jakarta"

var wib = func() *time.Location {
	if loc, err := time.LoadLocation(timeZone); err == nil {
		return loc
	}
	return time.FixedZone("WIB", 7*3600)
}()

const dateLayout = "2006-01-02"

type Usecase struct {
	reports  repository.ReportRepository
	settings repository.SettingsRepository
}

func NewUsecase(reports repository.ReportRepository, settings repository.SettingsRepository) *Usecase {
	return &Usecase{reports: reports, settings: settings}
}

func (u *Usecase) Sales(ctx context.Context, days int, channel entity.SalesChannel) (*entity.SalesReport, error) {
	if !slices.Contains(entity.SalesReportDays, days) {
		return nil, apperror.New(apperror.ValidationFailed, "invalid days").
			WithDetails(map[string]string{"days": "one of 7, 30, 90"})
	}
	if err := validChannel(channel); err != nil {
		return nil, err
	}

	now := clock.Now().In(wib)
	tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, wib)
	from := tomorrow.AddDate(0, 0, -days)
	// The previous period too, for the comparison.
	before := from.AddDate(0, 0, -days)

	sales, err := u.reports.SalesByDay(ctx, before, tomorrow, timeZone, channel)
	if err != nil {
		return nil, internal(ctx, err)
	}
	top, err := u.reports.TopProducts(ctx, from, tomorrow, channel, entity.TopProductsLimit)
	if err != nil {
		return nil, internal(ctx, err)
	}

	byDate := make(map[string]entity.SalesTotals, len(sales))
	for _, d := range sales {
		byDate[d.Date] = d.SalesTotals
	}
	out := &entity.SalesReport{Days: days, From: from.UTC(), To: tomorrow.UTC(), TopProducts: top,
		Daily: make([]entity.SalesDay, 0, days)}
	for d := before; d.Before(from); d = d.AddDate(0, 0, 1) {
		out.Previous = out.Previous.Add(byDate[d.Format(dateLayout)])
	}
	for d := from; d.Before(tomorrow); d = d.AddDate(0, 0, 1) {
		t := byDate[d.Format(dateLayout)]
		out.Daily = append(out.Daily, entity.SalesDay{Date: d.Format(dateLayout), SalesTotals: t})
		out.Period = out.Period.Add(t)
	}
	out.Today = byDate[tomorrow.AddDate(0, 0, -1).Format(dateLayout)]
	out.Yesterday = byDate[tomorrow.AddDate(0, 0, -2).Format(dateLayout)]
	return out, nil
}

func validChannel(c entity.SalesChannel) error {
	if c.Valid() {
		return nil
	}
	return apperror.New(apperror.ValidationFailed, "invalid channel").
		WithDetails(map[string]string{"channel": "one of online, store, shopee"})
}

func internal(ctx context.Context, err error) error {
	logger.ErrorCtx(ctx, "failed to build report", "error", err)
	return apperror.New(apperror.InternalError, "failed to build report")
}
