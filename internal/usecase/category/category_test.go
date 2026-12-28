package category

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/utils"
)

// fakeRepo keeps categories in memory.
type fakeRepo struct {
	rows map[string]entity.Category
}

func newFakeRepo() *fakeRepo { return &fakeRepo{rows: map[string]entity.Category{}} }

func (f *fakeRepo) FindAll(_ context.Context, _ entity.CategoryFilter) (*entity.CategoryListResult, error) {
	out := &entity.CategoryListResult{}
	for _, c := range f.rows {
		out.Items = append(out.Items, c)
	}
	return out, nil
}

func (f *fakeRepo) FindByID(_ context.Context, id string, _ ...*gorm.DB) (*entity.Category, error) {
	c, ok := f.rows[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return &c, nil
}

func (f *fakeRepo) FindBySlug(_ context.Context, slug string) (*entity.Category, error) {
	for _, c := range f.rows {
		if c.Slug == slug {
			return &c, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

// SlugTaken matches any language, like the real repository.
func (f *fakeRepo) SlugTaken(_ context.Context, _ *gorm.DB, slug, exceptID string) (bool, error) {
	for _, c := range f.rows {
		if c.ID == exceptID {
			continue
		}
		for _, s := range c.Slugs() {
			if s == slug {
				return true, nil
			}
		}
	}
	return false, nil
}

func (f *fakeRepo) HasChildren(_ context.Context, _ *gorm.DB, id string) (bool, error) {
	for _, c := range f.rows {
		if c.ParentID != nil && *c.ParentID == id {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRepo) Create(_ context.Context, _ *gorm.DB, c *entity.Category) error {
	c.ID = utils.NewID()
	f.rows[c.ID] = *c
	return nil
}

func (f *fakeRepo) Update(_ context.Context, _ *gorm.DB, c *entity.Category) error {
	f.rows[c.ID] = *c
	return nil
}

func (f *fakeRepo) Delete(_ context.Context, _ *gorm.DB, id string) error {
	delete(f.rows, id)
	return nil
}

type fakeTM struct{}

func (fakeTM) WithTransaction(_ context.Context, fn func(tx *gorm.DB) error) error { return fn(nil) }

func newTestUsecase(t *testing.T) (*Usecase, *fakeRepo) {
	t.Helper()
	repo := newFakeRepo()
	return NewUsecase(repo, fakeTM{}), repo
}

func mustCreate(t *testing.T, uc *Usecase, in entity.Category) *entity.Category {
	t.Helper()
	out, err := uc.Create(context.Background(), in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Name, err)
	}
	return out
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func ptr(s string) *string { return &s }

func TestCreateSlug(t *testing.T) {
	cases := []struct {
		name, slug, want string
	}{
		{"Baju Pria", "", "baju-pria"},
		{"Baju Wanita", "Fashion Wanita!", "fashion-wanita"},
	}
	for _, tc := range cases {
		uc, _ := newTestUsecase(t)
		out := mustCreate(t, uc, entity.Category{Name: tc.name, Slug: tc.slug})
		if out.Slug != tc.want {
			t.Errorf("slug of %q = %q, want %q", tc.name, out.Slug, tc.want)
		}
	}
}

func TestCreateValidation(t *testing.T) {
	cases := []struct {
		label string
		in    entity.Category
	}{
		{"empty name", entity.Category{Name: "  "}},
		{"slug without letters", entity.Category{Name: "Baju", Slug: "!!!"}},
		{"parent not uuid", entity.Category{Name: "Baju", ParentID: ptr("abc")}},
		{"parent missing", entity.Category{Name: "Baju", ParentID: ptr(utils.NewID())}},
	}
	for _, tc := range cases {
		uc, _ := newTestUsecase(t)
		_, err := uc.Create(context.Background(), tc.in)
		if err == nil {
			t.Errorf("%s: expected error", tc.label)
			continue
		}
		wantCode(t, err, apperror.ValidationFailed)
	}
}

func TestCreateSlugTaken(t *testing.T) {
	uc, _ := newTestUsecase(t)
	mustCreate(t, uc, entity.Category{Name: "Elektronik"})
	_, err := uc.Create(context.Background(), entity.Category{Name: "elektronik"})
	wantCode(t, err, apperror.CategorySlugTaken)
}

func TestUpdateRejectsCycle(t *testing.T) {
	uc, _ := newTestUsecase(t)
	root := mustCreate(t, uc, entity.Category{Name: "Fashion"})
	child := mustCreate(t, uc, entity.Category{Name: "Baju", ParentID: &root.ID})

	root.ParentID = &child.ID
	_, err := uc.Update(context.Background(), *root)
	wantCode(t, err, apperror.ValidationFailed)

	root.ParentID = &root.ID
	_, err = uc.Update(context.Background(), *root)
	wantCode(t, err, apperror.ValidationFailed)
}

func TestDeleteWithChildren(t *testing.T) {
	uc, repo := newTestUsecase(t)
	root := mustCreate(t, uc, entity.Category{Name: "Fashion"})
	child := mustCreate(t, uc, entity.Category{Name: "Baju", ParentID: &root.ID})

	wantCode(t, uc.Delete(context.Background(), root.ID), apperror.CategoryInUse)

	if err := uc.Delete(context.Background(), child.ID); err != nil {
		t.Fatalf("delete child: %v", err)
	}
	if err := uc.Delete(context.Background(), root.ID); err != nil {
		t.Fatalf("delete root: %v", err)
	}
	if len(repo.rows) != 0 {
		t.Fatalf("rows left: %d", len(repo.rows))
	}
}

func TestGetNotFound(t *testing.T) {
	uc, _ := newTestUsecase(t)
	_, err := uc.Get(context.Background(), utils.NewID())
	wantCode(t, err, apperror.CategoryNotFound)
	_, err = uc.Get(context.Background(), "not-a-uuid")
	wantCode(t, err, apperror.CategoryNotFound)
}

func TestGetActiveBySlug(t *testing.T) {
	uc, _ := newTestUsecase(t)
	mustCreate(t, uc, entity.Category{Name: "Elektronik", IsActive: true})
	mustCreate(t, uc, entity.Category{Name: "Arsip", IsActive: false})

	if c, err := uc.GetActiveBySlug(context.Background(), "elektronik"); err != nil || c.Name != "Elektronik" {
		t.Fatalf("active slug: %v %v", c, err)
	}
	_, err := uc.GetActiveBySlug(context.Background(), "arsip")
	wantCode(t, err, apperror.CategoryNotFound)
	_, err = uc.GetActiveBySlug(context.Background(), "tidak-ada")
	wantCode(t, err, apperror.CategoryNotFound)
}

func TestTranslations(t *testing.T) {
	uc, _ := newTestUsecase(t)
	out := mustCreate(t, uc, entity.Category{Name: "Pakaian Pria", Translations: map[string]entity.CategoryTranslation{
		"en": {Name: "  Men's Clothing "},
	}})
	if got := out.Translations["en"]; got.Name != "Men's Clothing" || got.Slug != "men-s-clothing" {
		t.Errorf("en = %+v", got)
	}
	if got := out.Localized("en"); got.Name != "Men's Clothing" || got.Slug != "men-s-clothing" {
		t.Errorf("Localized(en) = %+v", got)
	}
	if got := out.Slugs(); got["id"] != "pakaian-pria" || got["en"] != "men-s-clothing" {
		t.Errorf("Slugs = %v", got)
	}

	// An empty translation is dropped; the category falls back to id.
	plain := mustCreate(t, uc, entity.Category{Name: "Sepatu", Translations: map[string]entity.CategoryTranslation{"en": {}}})
	if len(plain.Translations) != 0 || plain.Slugs()["en"] != "sepatu" {
		t.Errorf("empty translation kept: %+v", plain.Translations)
	}
}

func TestTranslationErrors(t *testing.T) {
	uc, _ := newTestUsecase(t)
	mustCreate(t, uc, entity.Category{Name: "Pakaian Pria", Translations: map[string]entity.CategoryTranslation{"en": {Name: "Shoes"}}})

	cases := []struct {
		label, field, code string
		in                 entity.Category
	}{
		{"slug without name", "translations.en.name", apperror.ValidationFailed,
			entity.Category{Name: "Tas", Translations: map[string]entity.CategoryTranslation{"en": {Slug: "bags"}}}},
		{"unsupported language", "translations.fr", apperror.ValidationFailed,
			entity.Category{Name: "Tas", Translations: map[string]entity.CategoryTranslation{"fr": {Name: "Sacs"}}}},
		// "shoes" is another category's en slug, so it cannot be an id slug.
		{"id slug used in en", "slug", apperror.CategorySlugTaken, entity.Category{Name: "Shoes"}},
		{"en slug used in id", "translations.en.slug", apperror.CategorySlugTaken,
			entity.Category{Name: "Tas", Translations: map[string]entity.CategoryTranslation{"en": {Name: "Pakaian Pria"}}}},
	}
	for _, tc := range cases {
		_, err := uc.Create(context.Background(), tc.in)
		var ae *apperror.AppError
		if !errors.As(err, &ae) || ae.BizCode != tc.code || ae.Details[tc.field] == "" {
			t.Errorf("%s: want %s on %s, got %v", tc.label, tc.code, tc.field, err)
		}
	}

	// The same category may use one slug in both languages.
	mustCreate(t, uc, entity.Category{Name: "Batik", Translations: map[string]entity.CategoryTranslation{"en": {Name: "Batik"}}})
}
