package inventory

import (
	"context"
	"errors"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
)

type fakeRepo struct {
	stock     entity.StockFilter
	lowAt     int
	movements entity.StockMovementFilter
	err       error
}

func (f *fakeRepo) Stock(_ context.Context, sf entity.StockFilter, lowAt int) (*entity.StockList, error) {
	f.stock, f.lowAt = sf, lowAt
	return &entity.StockList{}, f.err
}

func (f *fakeRepo) Movements(_ context.Context, mf entity.StockMovementFilter) (*entity.StockLedger, error) {
	f.movements = mf
	return &entity.StockLedger{}, f.err
}

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != apperror.ValidationFailed {
		t.Fatalf("error = %v, want VALIDATION_FAILED", err)
	}
	if _, ok := appErr.Details[field]; !ok {
		t.Fatalf("details = %v, want %s", appErr.Details, field)
	}
}

func TestStockDefaults(t *testing.T) {
	repo := &fakeRepo{}
	uc := NewUsecase(repo)
	if _, err := uc.Stock(context.Background(), entity.StockFilter{Search: "  kaos  ", Limit: 500}); err != nil {
		t.Fatal(err)
	}
	got := repo.stock
	if got.Search != "kaos" || got.Sort != entity.StockSortName || got.Page != 1 || got.Limit != 20 {
		t.Errorf("filter = %+v", got)
	}
	if repo.lowAt != entity.LowStockThreshold {
		t.Errorf("lowAt = %d", repo.lowAt)
	}

	long := strings.Repeat("é", 150)
	_, _ = uc.Stock(context.Background(), entity.StockFilter{Search: long, Level: entity.StockLevelOut, Sort: entity.StockSortAvailable, Page: 3, Limit: 50})
	if n := len([]rune(repo.stock.Search)); n != 100 || repo.stock.Page != 3 || repo.stock.Limit != 50 {
		t.Errorf("search runes = %d, filter = %+v", n, repo.stock)
	}
}

func TestStockRejects(t *testing.T) {
	uc := NewUsecase(&fakeRepo{})
	_, err := uc.Stock(context.Background(), entity.StockFilter{Level: "empty"})
	wantField(t, err, "level")
	_, err = uc.Stock(context.Background(), entity.StockFilter{Sort: "price"})
	wantField(t, err, "sort")
}

func TestMovements(t *testing.T) {
	repo := &fakeRepo{}
	uc := NewUsecase(repo)
	if _, err := uc.Movements(context.Background(), entity.StockMovementFilter{Reason: entity.StockReasonOrderCommit}); err != nil {
		t.Fatal(err)
	}
	if repo.movements.Reason != entity.StockReasonOrderCommit || repo.movements.Limit != 20 {
		t.Errorf("filter = %+v", repo.movements)
	}
	_, err := uc.Movements(context.Background(), entity.StockMovementFilter{Reason: "theft"})
	wantField(t, err, "reason")

	repo.err = errors.New("db down")
	_, err = uc.Movements(context.Background(), entity.StockMovementFilter{})
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != apperror.InternalError {
		t.Errorf("error = %v", err)
	}
}
