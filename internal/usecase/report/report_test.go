package report

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
)

type fakeRepo struct {
	repository.ReportRepository
	days     []entity.SalesDay
	from, to time.Time
	topFrom  time.Time
	tz       string
	topLimit int
}

func (f *fakeRepo) SalesByDay(_ context.Context, from, to time.Time, tz string, _ entity.SalesChannel) ([]entity.SalesDay, error) {
	f.from, f.to, f.tz = from, to, tz
	return f.days, nil
}

func (f *fakeRepo) TopProducts(_ context.Context, from, _ time.Time, _ entity.SalesChannel, limit int) ([]entity.TopProduct, error) {
	f.topFrom, f.topLimit = from, limit
	return []entity.TopProduct{{Name: "Bola Basket", Quantity: 3}}, nil
}

func day(date string, revenue int64, orders int) entity.SalesDay {
	return entity.SalesDay{Date: date, SalesTotals: entity.SalesTotals{
		Revenue: decimal.NewFromInt(revenue), Orders: orders, Items: orders * 2}}
}

func TestSales(t *testing.T) {
	// 01:00 WIB on the 29th: still the 28th in UTC.
	clock.Set(func() time.Time { return time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC) })
	t.Cleanup(func() { clock.Set(nil) })

	repo := &fakeRepo{days: []entity.SalesDay{
		day("2026-12-16", 100000, 1), // previous period
		day("2026-12-22", 50000, 1),  // previous period, its last day
		day("2026-12-23", 200000, 2), // first day of the period
		day("2026-12-28", 30000, 1),  // yesterday
		day("2026-12-29", 100000, 3), // today
	}}
	r, err := NewUsecase(repo, nil).Sales(context.Background(), 7, "")
	if err != nil {
		t.Fatal(err)
	}

	wantTo := time.Date(2026, 12, 29, 17, 0, 0, 0, time.UTC)   // 30th, 00:00 WIB
	wantFrom := time.Date(2026, 12, 22, 17, 0, 0, 0, time.UTC) // 23rd, 00:00 WIB
	if !repo.to.Equal(wantTo) || !repo.from.Equal(wantFrom.AddDate(0, 0, -7)) || repo.tz != "Asia/Jakarta" {
		t.Fatalf("SalesByDay(%v, %v, %q)", repo.from, repo.to, repo.tz)
	}
	if !r.From.Equal(wantFrom) || !r.To.Equal(wantTo) || !repo.topFrom.Equal(wantFrom) || repo.topLimit != 5 {
		t.Fatalf("period %v..%v, top from %v limit %d", r.From, r.To, repo.topFrom, repo.topLimit)
	}

	if len(r.Daily) != 7 || r.Daily[0].Date != "2026-12-23" || r.Daily[6].Date != "2026-12-29" {
		t.Fatalf("daily = %+v", r.Daily)
	}
	if r.Daily[1].Orders != 0 || !r.Daily[1].Revenue.IsZero() {
		t.Errorf("a day without sales = %+v", r.Daily[1])
	}
	if r.Period.Revenue.String() != "330000" || r.Period.Orders != 6 || r.Period.Items != 12 {
		t.Errorf("period = %+v", r.Period)
	}
	if r.Previous.Revenue.String() != "150000" || r.Previous.Orders != 2 {
		t.Errorf("previous = %+v", r.Previous)
	}
	if r.Today.Orders != 3 || r.Yesterday.Revenue.String() != "30000" {
		t.Errorf("today = %+v, yesterday = %+v", r.Today, r.Yesterday)
	}
	if got := r.Period.AverageOrder().String(); got != "55000" {
		t.Errorf("average order = %s", got)
	}
	if len(r.TopProducts) != 1 {
		t.Errorf("top = %+v", r.TopProducts)
	}
}

func TestSalesDays(t *testing.T) {
	uc := NewUsecase(&fakeRepo{}, nil)
	for _, d := range []int{30, 90} {
		r, err := uc.Sales(context.Background(), d, "")
		if err != nil || len(r.Daily) != d {
			t.Errorf("Sales(%d) = %d days, %v", d, len(r.Daily), err)
		}
	}
	for _, d := range []int{0, -1, 8, 365} {
		_, err := uc.Sales(context.Background(), d, "")
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.BizCode != apperror.ValidationFailed {
			t.Errorf("Sales(%d) error = %v, want VALIDATION_FAILED", d, err)
		}
	}
}

func TestAverageOrder(t *testing.T) {
	if got := (entity.SalesTotals{}).AverageOrder(); !got.IsZero() {
		t.Errorf("no orders: %s", got)
	}
	got := entity.SalesTotals{Revenue: decimal.NewFromInt(100000), Orders: 3}.AverageOrder()
	if got.String() != "33333" {
		t.Errorf("rounded: %s", got)
	}
}
