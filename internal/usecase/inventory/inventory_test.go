package inventory

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/repository"
)

type fakeTM struct{}

func (fakeTM) WithTransaction(_ context.Context, fn func(tx *gorm.DB) error) error { return fn(nil) }

const (
	online = "0194f000-0000-7000-8000-000000000001"
	other  = "0194f000-0000-7000-8000-000000000002"
)

type fakeRepo struct {
	repository.InventoryRepository
	stock      entity.StockFilter
	ledger     entity.LedgerFilter
	warehouses map[string]*entity.Warehouse
	reserved   map[string]bool
	codes      map[string]string // code → id
	units      map[string]*entity.Unit
}

func newRepo() *fakeRepo {
	return &fakeRepo{
		warehouses: map[string]*entity.Warehouse{
			online: {ID: online, Code: "UTAMA", Name: "Gudang Utama", IsActive: true, IsOnline: true, IsSystem: true},
			other:  {ID: other, Code: "B", Name: "Gudang B", IsActive: true},
		},
		reserved: map[string]bool{},
		codes:    map[string]string{"UTAMA": online, "B": other},
		units:    map[string]*entity.Unit{},
	}
}

func (f *fakeRepo) Stock(_ context.Context, sf entity.StockFilter) (*entity.StockList, error) {
	f.stock = sf
	return &entity.StockList{}, nil
}

func (f *fakeRepo) Ledger(_ context.Context, lf entity.LedgerFilter) (*entity.Ledger, error) {
	f.ledger = lf
	return &entity.Ledger{}, nil
}

func (f *fakeRepo) Warehouses(context.Context, bool) ([]entity.Warehouse, error) {
	var out []entity.Warehouse
	for _, w := range f.warehouses {
		out = append(out, *w)
	}
	return out, nil
}

func (f *fakeRepo) Warehouse(_ context.Context, _ *gorm.DB, id string) (*entity.Warehouse, error) {
	w, ok := f.warehouses[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	c := *w
	return &c, nil
}

func (f *fakeRepo) WarehouseCodeTaken(_ context.Context, _ *gorm.DB, code, except string) (bool, error) {
	id, ok := f.codes[code]
	return ok && id != except, nil
}

func (f *fakeRepo) CreateWarehouse(_ context.Context, _ *gorm.DB, w *entity.Warehouse) error {
	c := *w
	f.warehouses[w.ID], f.codes[w.Code] = &c, w.ID
	return nil
}

func (f *fakeRepo) SetWarehouseActive(_ context.Context, _ *gorm.DB, id string, active bool) error {
	f.warehouses[id].IsActive = active
	return nil
}

func (f *fakeRepo) SetOnlineWarehouse(_ context.Context, _ *gorm.DB, id string) error {
	for _, w := range f.warehouses {
		w.IsOnline = w.ID == id
	}
	return nil
}

func (f *fakeRepo) WarehouseReserved(_ context.Context, _ *gorm.DB, id string) (bool, error) {
	return f.reserved[id], nil
}

func (f *fakeRepo) Unit(_ context.Context, _ *gorm.DB, id string) (*entity.Unit, error) {
	u, ok := f.units[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	c := *u
	return &c, nil
}

func (f *fakeRepo) UnitCodeTaken(_ context.Context, _ *gorm.DB, code, except string) (bool, error) {
	for _, u := range f.units {
		if u.Code == code && u.ID != except {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRepo) CreateUnit(_ context.Context, _ *gorm.DB, u *entity.Unit) error {
	c := *u
	f.units[u.ID] = &c
	return nil
}

func (f *fakeRepo) UpdateUnit(_ context.Context, _ *gorm.DB, u *entity.Unit) error {
	c := *u
	c.InUse = f.units[u.ID].InUse
	f.units[u.ID] = &c
	return nil
}

// fakeBranches is one head office.
type fakeBranches struct{ repository.BranchRepository }

const hq = "0194f000-0000-7000-8000-0000000000b1"

func (fakeBranches) Get(context.Context, *gorm.DB, string) (*entity.Branch, error) {
	return &entity.Branch{ID: hq, Name: "Pusat", IsHQ: true, IsActive: true}, nil
}

func wantCode(t *testing.T, err error, code string) *apperror.AppError {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != code {
		t.Fatalf("error = %v, want %s", err, code)
	}
	return appErr
}

func TestStockDefaults(t *testing.T) {
	repo := newRepo()
	uc := NewUsecase(repo, fakeBranches{}, fakeTM{})
	if _, err := uc.Stock(context.Background(), entity.StockFilter{Search: "  kaos  ", Limit: 500}); err != nil {
		t.Fatal(err)
	}
	got := repo.stock
	if got.Search != "kaos" || got.Sort != entity.StockSortName || got.Page != 1 || got.Limit != 20 {
		t.Errorf("filter = %+v", got)
	}
}

func TestStockRejectsBadFilters(t *testing.T) {
	uc := NewUsecase(newRepo(), fakeBranches{}, fakeTM{})
	ctx := context.Background()
	for name, f := range map[string]entity.StockFilter{
		"level":     {Levels: []entity.StockLevel{entity.StockLevelLow, "some"}},
		"sort":      {Sort: "price"},
		"warehouse": {WarehouseIDs: []string{"nope"}},
	} {
		if _, err := uc.Stock(ctx, f); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if _, err := uc.Ledger(ctx, entity.LedgerFilter{Type: "gift"}); err == nil {
		t.Error("ledger type: want an error")
	}
}

func TestSaveWarehouseCode(t *testing.T) {
	repo := newRepo()
	uc := NewUsecase(repo, fakeBranches{}, fakeTM{})
	ctx := context.Background()
	w, err := uc.SaveWarehouse(ctx, "", entity.Warehouse{Code: " tk-1 ", Name: " Toko 1 "})
	if err != nil {
		t.Fatal(err)
	}
	if w.Code != "TK-1" || w.Name != "Toko 1" || !w.IsActive {
		t.Errorf("warehouse = %+v", w)
	}
	_, err = uc.SaveWarehouse(ctx, "", entity.Warehouse{Code: "utama", Name: "X"})
	wantCode(t, err, apperror.WarehouseCodeTaken)
	_, err = uc.SaveWarehouse(ctx, "", entity.Warehouse{Code: "a b", Name: "X"})
	wantCode(t, err, apperror.ValidationFailed)
}

func TestDeactivateWarehouse(t *testing.T) {
	repo := newRepo()
	uc := NewUsecase(repo, fakeBranches{}, fakeTM{})
	ctx := context.Background()
	_, err := uc.SetWarehouseActive(ctx, online, false)
	wantCode(t, err, apperror.WarehouseNotEmpty)

	repo.warehouses[other].HasStock = true
	_, err = uc.SetWarehouseActive(ctx, other, false)
	wantCode(t, err, apperror.WarehouseNotEmpty)

	repo.warehouses[other].HasStock = false
	w, err := uc.SetWarehouseActive(ctx, other, false)
	if err != nil || w.IsActive {
		t.Fatalf("warehouse = %+v, err = %v", w, err)
	}
}

func TestSetOnlineWarehouse(t *testing.T) {
	repo := newRepo()
	uc := NewUsecase(repo, fakeBranches{}, fakeTM{})
	ctx := context.Background()

	repo.reserved[online] = true
	_, err := uc.SetOnlineWarehouse(ctx, other)
	wantCode(t, err, apperror.WarehouseHasReservations)

	repo.reserved[online] = false
	w, err := uc.SetOnlineWarehouse(ctx, other)
	if err != nil || !w.IsOnline || repo.warehouses[online].IsOnline {
		t.Fatalf("warehouse = %+v, err = %v", w, err)
	}
}

func TestSaveUnit(t *testing.T) {
	repo := newRepo()
	uc := NewUsecase(repo, fakeBranches{}, fakeTM{})
	ctx := context.Background()
	u, err := uc.SaveUnit(ctx, "", entity.Unit{Code: "dus", Name: "Dus"})
	if err != nil || u.Code != "DUS" {
		t.Fatalf("unit = %+v, err = %v", u, err)
	}
	_, err = uc.SaveUnit(ctx, "", entity.Unit{Code: "DUS", Name: "Dus lagi"})
	wantCode(t, err, apperror.UnitCodeTaken)

	repo.units[u.ID].InUse, repo.units[u.ID].AllowDecimal = true, true
	_, err = uc.SaveUnit(ctx, u.ID, entity.Unit{Code: "DUS", Name: "Dus", IsActive: true})
	wantCode(t, err, apperror.UnitInUse)
}
