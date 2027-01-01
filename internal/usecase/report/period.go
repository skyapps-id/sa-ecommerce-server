package report

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
)

func period(from, to *time.Time) (entity.Period, error) {
	today := clock.Today()
	p := entity.Period{From: today.AddDate(0, 0, 1-today.Day()), To: today}
	if to != nil {
		p.To = *to
		if from == nil {
			p.From = to.AddDate(0, 0, 1-to.Day())
		}
	}
	if from != nil {
		p.From = *from
	}
	fail := func(field, reason string) (entity.Period, error) {
		return p, apperror.New(apperror.ValidationFailed, "invalid period").
			WithDetails(map[string]string{field: reason})
	}
	if p.To.Before(p.From) {
		return fail("to", "must not be before from")
	}
	if p.Days() > entity.MaxReportDays {
		return fail("from", "at most 366 days")
	}
	return p, nil
}

// Table runs the report with this code: one page of it, or all its rows.
func (u *Usecase) Table(ctx context.Context, code string, from, to *time.Time, group string, channel entity.SalesChannel, page int, all bool) (*entity.TableReport, error) {
	p, err := period(from, to)
	if err != nil {
		return nil, err
	}
	if group == "" {
		group = entity.ReportGroups[0]
	}
	if !entity.ValidReportGroup(group) {
		return nil, apperror.New(apperror.ValidationFailed, "invalid group").
			WithDetails(map[string]string{"group": "one of day, week, month"})
	}
	if err := validChannel(channel); err != nil {
		return nil, err
	}
	tax := entity.DefaultTaxSettings()
	if _, err := u.settings.Get(ctx, entity.SettingTax, &tax); err != nil {
		return nil, internal(ctx, err)
	}
	loyalty := entity.DefaultLoyaltySettings()
	if _, err := u.settings.Get(ctx, entity.SettingLoyalty, &loyalty); err != nil {
		return nil, internal(ctx, err)
	}
	tiers, err := json.Marshal(loyalty.Tiers)
	if err != nil {
		return nil, internal(ctx, err)
	}
	rate := "0"
	if tax.TaxEnabled {
		rate = tax.PurchaseTaxRate.String()
	}
	out, err := u.reports.Table(ctx, code, entity.TableQuery{Period: p, Group: group, Channel: channel, Page: max(page, 1), All: all,
		Today: clock.Today(), TaxRate: rate, Tiers: string(tiers)})
	if errors.Is(err, repository.ErrCompanyOnly) {
		return nil, apperror.New(apperror.Forbidden, "this report is for those who work in every branch")
	}
	if err != nil {
		return nil, internal(ctx, err)
	}
	if out == nil {
		return nil, apperror.New(apperror.NotFound, "no such report")
	}
	return out, nil
}

func (u *Usecase) Profit(ctx context.Context, from, to *time.Time) (*entity.ProfitReport, error) {
	p, err := period(from, to)
	if err != nil {
		return nil, err
	}
	tax := entity.DefaultTaxSettings()
	if _, err := u.settings.Get(ctx, entity.SettingTax, &tax); err != nil {
		return nil, internal(ctx, err)
	}
	out := &entity.ProfitReport{Period: p, PreviousPeriod: p.Before(), TaxEnabled: tax.TaxEnabled}
	for _, x := range []struct {
		period entity.Period
		dst    *entity.ProfitFigures
	}{{out.Period, &out.Now}, {out.PreviousPeriod, &out.Previous}} {
		f, err := u.reports.Profit(ctx, x.period)
		if err != nil {
			return nil, internal(ctx, err)
		}
		if tax.TaxEnabled {
			f.OutputTax = taxInside(f.Goods.Sub(f.Discount), tax.PurchaseTaxRate)
		}
		// Whole rupiah before adding up, so the lines shown always match their totals.
		for _, d := range []*decimal.Decimal{&f.COGS, &f.ReturnDifference, &f.StockDifference} {
			*d = d.Round(0)
		}
		*x.dst = *f
	}
	return out, nil
}

// taxInside is the VAT in a price that includes it.
func taxInside(amount, rate decimal.Decimal) decimal.Decimal {
	return amount.Mul(rate).Div(rate.Add(decimal.NewFromInt(100))).Round(0)
}

func (u *Usecase) Purchases(ctx context.Context, from, to *time.Time) (*entity.PurchaseReport, error) {
	p, err := period(from, to)
	if err != nil {
		return nil, err
	}
	out, err := u.reports.Purchases(ctx, p, entity.ReportSupplierLimit)
	if err != nil {
		return nil, internal(ctx, err)
	}
	return out, nil
}

func (u *Usecase) GatewayFees(ctx context.Context, from, to *time.Time) (*entity.GatewayFeeReport, error) {
	p, err := period(from, to)
	if err != nil {
		return nil, err
	}
	rows, err := u.reports.GatewayFees(ctx, p)
	if err != nil {
		return nil, internal(ctx, err)
	}
	out := &entity.GatewayFeeReport{Period: p, Channels: rows}
	exact, rounded := decimal.Zero, decimal.Zero
	for i := range rows {
		exact = exact.Add(rows[i].Fee)
		rows[i].Fee = rows[i].Fee.Round(0)
		rounded = rounded.Add(rows[i].Fee)
		out.Gross = out.Gross.Add(rows[i].Gross)
		out.Received = out.Received.Add(rows[i].ReceivedAmount)
		out.Waiting = out.Waiting.Add(rows[i].Waiting)
	}
	// Payout fees are whole rupiah; the rounding goes to the biggest channel.
	out.Fee = exact.Round(0)
	if len(rows) > 0 {
		rows[0].Fee = rows[0].Fee.Add(out.Fee.Sub(rounded))
	}
	return out, nil
}

func (u *Usecase) StockValue(ctx context.Context) (*entity.StockValueReport, error) {
	out, err := u.reports.StockValue(ctx)
	if err != nil {
		return nil, internal(ctx, err)
	}
	return out, nil
}

func (u *Usecase) PayableAging(ctx context.Context) (*entity.PayableAgingReport, error) {
	rows, err := u.reports.PayableAging(ctx, clock.Today())
	if err != nil {
		return nil, internal(ctx, err)
	}
	out := &entity.PayableAgingReport{Suppliers: rows}
	for _, r := range rows {
		out.Total = out.Total.Add(r.DebtAging)
	}
	return out, nil
}
