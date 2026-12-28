package banner

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/utils"
)

// fakeRepo keeps banners in memory.
type fakeRepo struct {
	rows map[string]entity.Banner
}

func (f *fakeRepo) sorted() []entity.Banner {
	out := make([]entity.Banner, 0, len(f.rows))
	for _, b := range f.rows {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SortOrder < out[j].SortOrder })
	return out
}

func (f *fakeRepo) FindAll(context.Context) ([]entity.Banner, error) { return f.sorted(), nil }

func (f *fakeRepo) FindLive(_ context.Context, now time.Time, limit int) ([]entity.Banner, error) {
	var out []entity.Banner
	for _, b := range f.sorted() {
		if b.LiveAt(now) && len(out) < limit {
			out = append(out, b)
		}
	}
	return out, nil
}

func (f *fakeRepo) FindByID(_ context.Context, id string, _ ...*gorm.DB) (*entity.Banner, error) {
	b, ok := f.rows[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return &b, nil
}

func (f *fakeRepo) Count(context.Context, *gorm.DB) (int64, error) { return int64(len(f.rows)), nil }

func (f *fakeRepo) Create(_ context.Context, _ *gorm.DB, b *entity.Banner) error {
	b.ID = utils.NewID()
	f.rows[b.ID] = *b
	return nil
}

func (f *fakeRepo) Update(_ context.Context, _ *gorm.DB, b *entity.Banner) error {
	f.rows[b.ID] = *b
	return nil
}

func (f *fakeRepo) SetSortOrder(_ context.Context, _ *gorm.DB, id string, order int) error {
	b := f.rows[id]
	b.SortOrder = order
	f.rows[id] = b
	return nil
}

func (f *fakeRepo) Delete(_ context.Context, _ *gorm.DB, id string) error {
	delete(f.rows, id)
	return nil
}

type fakeTM struct{}

func (fakeTM) WithTransaction(_ context.Context, fn func(tx *gorm.DB) error) error { return fn(nil) }

func newTestUsecase() (*Usecase, *fakeRepo) {
	repo := &fakeRepo{rows: map[string]entity.Banner{}}
	return NewUsecase(repo, fakeTM{}), repo
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func ptr[T any](v T) *T { return &v }

func valid(title string) entity.Banner {
	return entity.Banner{Title: title, ImageURL: "https://cdn.example.com/a.webp", IsActive: true}
}

func TestCreateValidates(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		edit  func(b *entity.Banner)
		field string
	}{
		{"empty title", func(b *entity.Banner) { b.Title = "  " }, "title"},
		{"relative image", func(b *entity.Banner) { b.ImageURL = "/a.webp" }, "image_url"},
		{"bad mobile image", func(b *entity.Banner) { b.MobileImageURL = ptr("ftp://x/a.png") }, "mobile_image_url"},
		{"protocol-relative link", func(b *entity.Banner) { b.LinkURL = ptr("//evil.example") }, "link_url"},
		{"script link", func(b *entity.Banner) { b.LinkURL = ptr("javascript:alert(1)") }, "link_url"},
		{"link with space", func(b *entity.Banner) { b.LinkURL = ptr("/search?q=a b") }, "link_url"},
		{"ends before start", func(b *entity.Banner) { b.StartsAt = &start; b.EndsAt = &start }, "ends_at"},
		{"unknown language", func(b *entity.Banner) {
			b.Translations = map[string]entity.BannerTranslation{"fr": {Title: "x"}}
		}, "translations.fr"},
		{"bad translated image", func(b *entity.Banner) {
			b.Translations = map[string]entity.BannerTranslation{"en": {ImageURL: "a.png"}}
		}, "translations.en.image_url"},
	}
	for _, tc := range cases {
		uc, _ := newTestUsecase()
		in := valid("Promo")
		tc.edit(&in)
		_, err := uc.Create(ctx, in)
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.BizCode != apperror.ValidationFailed {
			t.Errorf("%s: error = %v, want VALIDATION_FAILED", tc.name, err)
			continue
		}
		if _, ok := appErr.Details[tc.field]; !ok {
			t.Errorf("%s: details = %v, want field %s", tc.name, appErr.Details, tc.field)
		}
	}
}

func TestCreateNormalizes(t *testing.T) {
	uc, _ := newTestUsecase()
	in := valid("  Promo akhir tahun  ")
	in.LinkURL = ptr("  ")
	in.MobileImageURL = ptr("")
	in.Translations = map[string]entity.BannerTranslation{"en": {Title: " "}}
	out, err := uc.Create(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Title != "Promo akhir tahun" || out.LinkURL != nil || out.MobileImageURL != nil {
		t.Errorf("got %+v", out)
	}
	if len(out.Translations) != 0 {
		t.Errorf("empty translation kept: %v", out.Translations)
	}
	for _, link := range []string{"/categories/sepatu", "/search?q=kaos", "https://example.com/promo"} {
		in := valid("Link")
		in.LinkURL = ptr(link)
		if _, err := uc.Create(context.Background(), in); err != nil {
			t.Errorf("link %q refused: %v", link, err)
		}
	}
}

func TestCreateGoesLastAndUpdateKeepsOrder(t *testing.T) {
	ctx := context.Background()
	uc, _ := newTestUsecase()
	a, _ := uc.Create(ctx, valid("A"))
	b, _ := uc.Create(ctx, valid("B"))
	if a.SortOrder != 0 || b.SortOrder != 1 {
		t.Fatalf("orders %d, %d", a.SortOrder, b.SortOrder)
	}
	in := valid("B2")
	in.ID = b.ID
	in.SortOrder = 99
	out, err := uc.Update(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if out.SortOrder != 1 || out.Title != "B2" {
		t.Errorf("got %+v", out)
	}
}

func TestCreateLimit(t *testing.T) {
	uc, _ := newTestUsecase()
	for i := 0; i < MaxBanners; i++ {
		if _, err := uc.Create(context.Background(), valid("x")); err != nil {
			t.Fatal(err)
		}
	}
	_, err := uc.Create(context.Background(), valid("one too many"))
	wantCode(t, err, apperror.BannerLimitReached)
}

func TestReorder(t *testing.T) {
	ctx := context.Background()
	uc, _ := newTestUsecase()
	a, _ := uc.Create(ctx, valid("A"))
	b, _ := uc.Create(ctx, valid("B"))
	c, _ := uc.Create(ctx, valid("C"))

	for _, ids := range [][]string{
		{a.ID, b.ID},
		{a.ID, b.ID, b.ID},
		{a.ID, b.ID, utils.NewID()},
	} {
		_, err := uc.Reorder(ctx, ids)
		wantCode(t, err, apperror.ValidationFailed)
	}

	out, err := uc.Reorder(ctx, []string{c.ID, a.ID, b.ID})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{out[0].Title, out[1].Title, out[2].Title}
	if got[0] != "C" || got[1] != "A" || got[2] != "B" {
		t.Errorf("order %v", got)
	}
}

func TestNotFound(t *testing.T) {
	ctx := context.Background()
	uc, _ := newTestUsecase()
	_, err := uc.Get(ctx, "nope")
	wantCode(t, err, apperror.BannerNotFound)
	in := valid("x")
	in.ID = utils.NewID()
	_, err = uc.Update(ctx, in)
	wantCode(t, err, apperror.BannerNotFound)
	wantCode(t, uc.Delete(ctx, utils.NewID()), apperror.BannerNotFound)
}
