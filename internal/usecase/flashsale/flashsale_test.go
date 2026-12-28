package flashsale

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/auth/authfake"
	"sa-ecommerce/server/internal/utils"
)

var ctx = context.Background()

type fakeRepo struct {
	sales    map[string]*entity.FlashSale
	variants map[string]entity.FlashVariant
	ordered  map[string]bool
}

func newFake() *fakeRepo {
	return &fakeRepo{sales: map[string]*entity.FlashSale{}, variants: map[string]entity.FlashVariant{},
		ordered: map[string]bool{}}
}

func (f *fakeRepo) FindAll(context.Context, int) ([]entity.FlashSale, error) { return nil, nil }

func (f *fakeRepo) FindByID(_ context.Context, _ *gorm.DB, id string) (*entity.FlashSale, error) {
	s, ok := f.sales[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	c := *s
	c.Items = append([]entity.FlashSaleItem{}, s.Items...)
	return &c, nil
}

func (f *fakeRepo) FindCurrent(_ context.Context, now, upTo time.Time) (*entity.FlashSale, error) {
	for _, s := range f.sales {
		if s.Status(now) == entity.FlashSaleLive {
			return f.FindByID(ctx, nil, s.ID)
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeRepo) LockSchedule(context.Context, *gorm.DB) error { return nil }

func (f *fakeRepo) Overlapping(_ context.Context, _ *gorm.DB, s *entity.FlashSale) ([]entity.FlashSale, error) {
	var out []entity.FlashSale
	for _, o := range f.sales {
		if o.ID != s.ID && o.IsActive && o.Overlaps(*s) {
			out = append(out, *o)
		}
	}
	return out, nil
}

func (f *fakeRepo) Create(_ context.Context, _ *gorm.DB, s *entity.FlashSale) error {
	s.ID = utils.NewID()
	for i := range s.Items {
		s.Items[i].ID = utils.NewID()
	}
	c := *s
	f.sales[s.ID] = &c
	return nil
}

func (f *fakeRepo) Update(_ context.Context, _ *gorm.DB, s *entity.FlashSale) error {
	old := f.sales[s.ID]
	sold := map[string]int{}
	for _, it := range old.Items {
		sold[it.VariantID] = it.Sold
	}
	c := *s
	c.Items = append([]entity.FlashSaleItem{}, s.Items...)
	for i := range c.Items {
		if c.Items[i].ID == "" {
			c.Items[i].ID = utils.NewID()
		}
		c.Items[i].Sold = sold[c.Items[i].VariantID]
	}
	f.sales[s.ID] = &c
	return nil
}

func (f *fakeRepo) Delete(_ context.Context, _ *gorm.DB, id string) error {
	delete(f.sales, id)
	return nil
}

func (f *fakeRepo) HasOrders(_ context.Context, _ *gorm.DB, id string) (bool, error) {
	return f.ordered[id], nil
}

func (f *fakeRepo) Variants(_ context.Context, _ *gorm.DB, ids []string) ([]entity.FlashVariant, error) {
	var out []entity.FlashVariant
	for _, id := range ids {
		if v, ok := f.variants[id]; ok {
			out = append(out, v)
		}
	}
	return out, nil
}

func (f *fakeRepo) SearchVariants(context.Context, string, int) ([]entity.FlashVariant, error) {
	return nil, nil
}
func (f *fakeRepo) Claim(context.Context, *gorm.DB, string, int) (bool, error) { return false, nil }
func (f *fakeRepo) Release(context.Context, *gorm.DB, string) error            { return nil }

func (f *fakeRepo) variant(price int64) string {
	id := utils.NewID()
	f.variants[id] = entity.FlashVariant{Variant: entity.ProductVariant{ID: id, Price: decimal.NewFromInt(price), IsActive: true}}
	return id
}

func setup() (*Usecase, *fakeRepo) {
	f := newFake()
	return NewUsecase(f, authfake.TM{}), f
}

func wantCode(t *testing.T, err error, code string) *apperror.AppError {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
	return appErr
}

// input is a session from start to start+2h selling the variant at 40.000.
func input(start time.Time, variantID string) usecase.FlashSaleInput {
	return usecase.FlashSaleInput{
		Title: " Flash siang ", StartsAt: start, EndsAt: start.Add(2 * time.Hour), IsActive: true,
		Items: []usecase.FlashSaleItemInput{{VariantID: variantID, FlashPrice: decimal.NewFromInt(40000), Quota: 10}},
	}
}

func TestCreateValidates(t *testing.T) {
	uc, f := setup()
	v := f.variant(50000)
	start := clock.Now().Add(time.Hour)

	s, err := uc.Create(ctx, input(start, v))
	if err != nil {
		t.Fatal(err)
	}
	if s.Title != "Flash siang" || len(s.Items) != 1 || s.Items[0].SortOrder != 0 {
		t.Fatalf("created = %+v", s)
	}

	bad := []struct {
		name  string
		edit  func(*usecase.FlashSaleInput)
		field string
	}{
		{"no title", func(in *usecase.FlashSaleInput) { in.Title = " " }, "title"},
		{"ends before start", func(in *usecase.FlashSaleInput) { in.EndsAt = in.StartsAt }, "ends_at"},
		{"no items", func(in *usecase.FlashSaleInput) { in.Items = nil }, "items"},
		{"zero quota", func(in *usecase.FlashSaleInput) { in.Items[0].Quota = 0 }, "items[0].quota"},
		{"cents", func(in *usecase.FlashSaleInput) { in.Items[0].FlashPrice = decimal.RequireFromString("100.5") }, "items[0].flash_price"},
		{"not cheaper", func(in *usecase.FlashSaleInput) { in.Items[0].FlashPrice = decimal.NewFromInt(50000) }, "items[0].flash_price"},
		{"limit zero", func(in *usecase.FlashSaleInput) { zero := 0; in.Items[0].PerCustomerLimit = &zero }, "items[0].per_customer_limit"},
		{"in the past", func(in *usecase.FlashSaleInput) {
			in.StartsAt, in.EndsAt = clock.Now().Add(-3*time.Hour), clock.Now().Add(-time.Hour)
		}, "ends_at"},
	}
	for _, c := range bad {
		in := input(start.Add(10*time.Hour), v)
		c.edit(&in)
		_, err := uc.Create(ctx, in)
		if e := wantCode(t, err, apperror.ValidationFailed); e.Details[c.field] == "" {
			t.Errorf("%s: details = %v, want %s", c.name, e.Details, c.field)
		}
	}

	in := input(start, v)
	in.Items = append(in.Items, in.Items[0])
	if _, err := uc.Create(ctx, in); err == nil {
		t.Error("the same variant twice was accepted")
	}
	in = input(start, utils.NewID())
	in.Title = "Lain"
	in.StartsAt = start.Add(5 * time.Hour)
	in.EndsAt = start.Add(6 * time.Hour)
	wantCode(t, mustErr(uc.Create(ctx, in)), apperror.VariantNotFound)
}

func mustErr(_ *entity.FlashSale, err error) error { return err }

func TestActiveSessionsDoNotOverlap(t *testing.T) {
	uc, f := setup()
	v := f.variant(50000)
	start := clock.Now().Add(time.Hour)
	if _, err := uc.Create(ctx, input(start, v)); err != nil {
		t.Fatal(err)
	}
	wantCode(t, mustErr(uc.Create(ctx, input(start.Add(time.Hour), v))), apperror.FlashSaleOverlap)

	// Back to back is fine, and so is an inactive draft at the same time.
	if _, err := uc.Create(ctx, input(start.Add(2*time.Hour), v)); err != nil {
		t.Fatalf("back to back: %v", err)
	}
	draft := input(start.Add(time.Hour), v)
	draft.IsActive = false
	if _, err := uc.Create(ctx, draft); err != nil {
		t.Fatalf("inactive draft: %v", err)
	}
}

func TestStartedSessionLocks(t *testing.T) {
	uc, f := setup()
	v1, v2 := f.variant(50000), f.variant(30000)
	start := clock.Now().Add(time.Hour)
	in := input(start, v1)
	in.Items = append(in.Items, usecase.FlashSaleItemInput{VariantID: v2, FlashPrice: decimal.NewFromInt(20000), Quota: 5})
	s, err := uc.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	// Before the start anything may change.
	in.Items[0].FlashPrice = decimal.NewFromInt(35000)
	if _, err := uc.Update(ctx, s.ID, in); err != nil {
		t.Fatalf("update before start: %v", err)
	}

	defer clock.Set(nil)
	clock.Set(func() time.Time { return time.Now().Add(90 * time.Minute) })
	f.sales[s.ID].Items[0].Sold = 4

	price := in
	price.Items = append([]usecase.FlashSaleItemInput{}, in.Items...)
	price.Items[0].FlashPrice = decimal.NewFromInt(30000)
	wantCode(t, mustErr(uc.Update(ctx, s.ID, price)), apperror.FlashSaleLocked)

	moved := in
	moved.StartsAt = start.Add(time.Minute)
	wantCode(t, mustErr(uc.Update(ctx, s.ID, moved)), apperror.FlashSaleLocked)

	quota := in
	quota.Items = append([]usecase.FlashSaleItemInput{}, in.Items...)
	quota.Items[0].Quota = 3
	wantCode(t, mustErr(uc.Update(ctx, s.ID, quota)), apperror.FlashSaleLocked)

	removed := in
	removed.Items = in.Items[1:]
	wantCode(t, mustErr(uc.Update(ctx, s.ID, removed)), apperror.FlashSaleLocked)

	// Allowed while running: more quota, remove an unsold item, end later,
	// switch off.
	ok := in
	ok.Items = []usecase.FlashSaleItemInput{in.Items[0]}
	ok.Items[0].Quota = 20
	ok.EndsAt = start.Add(3 * time.Hour)
	ok.IsActive = false
	got, err := uc.Update(ctx, s.ID, ok)
	if err != nil {
		t.Fatalf("allowed update: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Quota != 20 || got.Items[0].Sold != 4 || got.IsActive {
		t.Fatalf("after update = %+v", got)
	}

	// Ended: nothing changes any more.
	clock.Set(func() time.Time { return time.Now().Add(5 * time.Hour) })
	wantCode(t, mustErr(uc.Update(ctx, s.ID, ok)), apperror.FlashSaleLocked)
}

func TestDeleteRefusesSessionWithOrders(t *testing.T) {
	uc, f := setup()
	v := f.variant(50000)
	s, err := uc.Create(ctx, input(clock.Now().Add(time.Hour), v))
	if err != nil {
		t.Fatal(err)
	}
	f.ordered[s.ID] = true
	wantCode(t, uc.Delete(ctx, s.ID), apperror.FlashSaleInUse)
	f.ordered[s.ID] = false
	if err := uc.Delete(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	wantCode(t, uc.Delete(ctx, s.ID), apperror.FlashSaleNotFound)
}

func TestCurrentHidesItemsNotForSale(t *testing.T) {
	uc, f := setup()
	if s, err := uc.Current(ctx); err != nil || s != nil {
		t.Fatalf("no session: %+v, %v", s, err)
	}
	id := utils.NewID()
	f.sales[id] = &entity.FlashSale{ID: id, StartsAt: clock.Now().Add(-time.Minute), EndsAt: clock.Now().Add(time.Hour),
		IsActive: true, Items: []entity.FlashSaleItem{
			{ID: "a", Variant: entity.ProductVariant{IsActive: true}, Product: entity.Product{Status: entity.ProductActive}, CategoryActive: true},
			{ID: "b", Variant: entity.ProductVariant{IsActive: true}, Product: entity.Product{Status: entity.ProductDraft}, CategoryActive: true},
		}}
	s, err := uc.Current(ctx)
	if err != nil || s == nil || len(s.Items) != 1 || s.Items[0].ID != "a" {
		t.Fatalf("current = %+v, %v", s, err)
	}
}
