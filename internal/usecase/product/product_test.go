package product

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/utils"
)

// fakeStore keeps products, variants, categories and posted opening stock in memory.
type fakeStore struct {
	products   map[string]entity.Product
	variants   map[string]entity.ProductVariant
	categories map[string]entity.Category
	// opening collects what PostOpening received; moved marks products with stock movements.
	opening    []entity.StockLineInput
	moved      map[string]bool
	units      map[string][]entity.VariantUnit
	lastFilter entity.ProductFilter
	lastLimit  int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		products:   map[string]entity.Product{},
		variants:   map[string]entity.ProductVariant{},
		categories: map[string]entity.Category{},
		moved:      map[string]bool{},
		units:      map[string][]entity.VariantUnit{},
	}
}

// ProductRepository

func (f *fakeStore) FindAll(_ context.Context, filter entity.ProductFilter) (*entity.ProductListResult, error) {
	f.lastFilter = filter
	return &entity.ProductListResult{}, nil
}

func (f *fakeStore) FindRelated(context.Context, string) ([]entity.RelatedProduct, error) {
	return nil, nil
}

func (f *fakeStore) FindByID(_ context.Context, id string, _ ...*gorm.DB) (*entity.Product, error) {
	p, ok := f.products[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	c := f.categories[p.CategoryID]
	p.Category = &entity.CategoryRef{ID: c.ID, Name: c.Name, Slug: c.Slug, IsActive: c.IsActive}
	p.HasMovements = f.moved[id]
	p.Variants = nil
	for _, v := range f.variants {
		if v.ProductID == id {
			p.Variants = append(p.Variants, v)
		}
	}
	return &p, nil
}

func (f *fakeStore) FindBySlug(ctx context.Context, slug string) (*entity.Product, error) {
	for id, p := range f.products {
		if p.Slug == slug {
			return f.FindByID(ctx, id)
		}
	}
	return nil, gorm.ErrRecordNotFound
}

// SlugTaken matches any language, like the real repository.
func (f *fakeStore) SlugTaken(_ context.Context, _ *gorm.DB, slug, exceptID string) (bool, error) {
	for _, p := range f.products {
		if p.ID == exceptID {
			continue
		}
		for _, s := range p.Slugs() {
			if s == slug {
				return true, nil
			}
		}
	}
	return false, nil
}

func (f *fakeStore) Create(_ context.Context, _ *gorm.DB, p *entity.Product) error {
	p.ID = utils.NewID()
	f.products[p.ID] = *p
	return nil
}

func (f *fakeStore) Update(_ context.Context, _ *gorm.DB, p *entity.Product) error {
	f.products[p.ID] = *p
	return nil
}

func (f *fakeStore) Delete(_ context.Context, _ *gorm.DB, id string) error {
	delete(f.products, id)
	for vid, v := range f.variants {
		if v.ProductID == id {
			delete(f.variants, vid)
		}
	}
	return nil
}

func (f *fakeStore) SetShopOnly(_ context.Context, _ *gorm.DB, ids []string, _ bool) ([]string, error) {
	return ids[:1], nil
}

func (f *fakeStore) SKUsTaken(_ context.Context, _ *gorm.DB, skus []string, exceptIDs []string) ([]string, error) {
	var taken []string
	for _, v := range f.variants {
		except := false
		for _, id := range exceptIDs {
			except = except || id == v.ID
		}
		for _, s := range skus {
			if s == v.SKU && !except {
				taken = append(taken, s)
			}
		}
	}
	return taken, nil
}

func (f *fakeStore) BarcodesTaken(_ context.Context, _ *gorm.DB, barcodes []string, exceptIDs []string) ([]string, error) {
	var taken []string
	for _, v := range f.variants {
		if slices.Contains(barcodes, v.Barcode) && !slices.Contains(exceptIDs, v.ID) {
			taken = append(taken, v.Barcode)
		}
	}
	return taken, nil
}

func (f *fakeStore) ProductsBySKU(context.Context, *gorm.DB, []string) (map[string]string, error) {
	return nil, nil
}

func (f *fakeStore) IDBySlug(context.Context, *gorm.DB, string) (string, error) { return "", nil }

func (f *fakeStore) UnitIDs(context.Context) (map[string]string, error) { return nil, nil }

func (f *fakeStore) CreateVariant(_ context.Context, _ *gorm.DB, v *entity.ProductVariant) error {
	v.ID = utils.NewID()
	f.variants[v.ID] = *v
	return nil
}

func (f *fakeStore) UpdateVariant(_ context.Context, _ *gorm.DB, v *entity.ProductVariant) error {
	old := f.variants[v.ID]
	v.StockOnHand, v.StockReserved = old.StockOnHand, old.StockReserved
	f.variants[v.ID] = *v
	return nil
}

func (f *fakeStore) DeleteVariants(_ context.Context, _ *gorm.DB, ids []string) error {
	for _, id := range ids {
		delete(f.variants, id)
	}
	return nil
}

func (f *fakeStore) ReplaceImages(_ context.Context, _ *gorm.DB, _ string, _ []entity.ProductImage) error {
	return nil
}

func (f *fakeStore) ReplaceVariantUnits(_ context.Context, _ *gorm.DB, id string, units []entity.VariantUnit) error {
	f.units[id] = units
	return nil
}

// PostOpening stands in for the stock documents: it adds the stock.
func (f *fakeStore) PostOpening(_ context.Context, _ *gorm.DB, _ string, lines []entity.StockLineInput) error {
	for _, l := range lines {
		v := f.variants[l.VariantID]
		v.StockOnHand += int(l.Qty.IntPart())
		f.variants[l.VariantID] = v
		f.opening = append(f.opening, l)
	}
	return nil
}

// fakeCategories adapts the store to CategoryRepository.
type fakeCategories struct{ *fakeStore }

func (f fakeCategories) FindAll(context.Context, entity.CategoryFilter) (*entity.CategoryListResult, error) {
	return &entity.CategoryListResult{}, nil
}

func (f fakeCategories) FindByID(_ context.Context, id string, _ ...*gorm.DB) (*entity.Category, error) {
	c, ok := f.categories[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return &c, nil
}

func (f fakeCategories) FindBySlug(_ context.Context, slug string) (*entity.Category, error) {
	for _, c := range f.categories {
		if c.Slug == slug {
			return &c, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f fakeCategories) SlugTaken(context.Context, *gorm.DB, string, string) (bool, error) {
	return false, nil
}
func (f fakeCategories) HasChildren(context.Context, *gorm.DB, string) (bool, error) {
	return false, nil
}
func (f fakeCategories) Create(context.Context, *gorm.DB, *entity.Category) error { return nil }
func (f fakeCategories) Update(context.Context, *gorm.DB, *entity.Category) error { return nil }
func (f fakeCategories) Delete(context.Context, *gorm.DB, string) error           { return nil }

type fakeTM struct{}

func (fakeTM) WithTransaction(_ context.Context, fn func(tx *gorm.DB) error) error { return fn(nil) }

func newTestUsecase(t *testing.T) (*Usecase, *fakeStore, string) {
	t.Helper()
	store := newFakeStore()
	cat := entity.Category{ID: utils.NewID(), Name: "Kaos", Slug: "kaos", IsActive: true}
	store.categories[cat.ID] = cat
	return NewUsecase(store, fakeCategories{store}, store, fakeTM{}), store, cat.ID
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	wantCode(t, err, apperror.ValidationFailed)
	var appErr *apperror.AppError
	errors.As(err, &appErr)
	if _, ok := appErr.Details[field]; !ok {
		t.Fatalf("details = %v, want field %s", appErr.Details, field)
	}
}

// shirt is a valid product with sizes S and M.
func shirt(categoryID string) entity.Product {
	return entity.Product{
		CategoryID:  categoryID,
		Name:        "  Kaos Polos  ",
		Status:      entity.ProductActive,
		OptionNames: []string{"Ukuran"},
		Variants: []entity.ProductVariant{
			{SKU: "KP-S", Options: map[string]string{"Ukuran": "S"}, Price: rp(75000), WeightGram: 200, IsActive: true, InitialStock: 10},
			{SKU: "KP-M", Options: map[string]string{"Ukuran": " M "}, Price: rp(80000), CompareAtPrice: rpp(100000), WeightGram: 220, IsActive: true},
		},
		Images: []entity.ProductImage{{URL: "https://cdn.example.com/kaos.webp", Alt: "Kaos"}},
	}
}

func TestNormalizeValid(t *testing.T) {
	p := shirt(utils.NewID())
	if err := normalize(&p); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if p.Name != "Kaos Polos" || p.Slug != "kaos-polos" {
		t.Errorf("name/slug = %q/%q", p.Name, p.Slug)
	}
	if p.Variants[1].Options["Ukuran"] != "M" || p.Variants[1].SortOrder != 1 {
		t.Errorf("variant not normalized: %+v", p.Variants[1])
	}
	if got := p.Variants[1].Label(p.OptionNames); got != "M" {
		t.Errorf("label = %q", got)
	}
}

func TestNormalizeDefaultsToDraft(t *testing.T) {
	p := shirt(utils.NewID())
	p.Status = ""
	if err := normalize(&p); err != nil || p.Status != entity.ProductDraft {
		t.Fatalf("status = %q, err = %v", p.Status, err)
	}
}

func TestNormalizeRejects(t *testing.T) {
	cases := []struct {
		label  string
		field  string
		mutate func(p *entity.Product)
	}{
		{"empty name", "name", func(p *entity.Product) { p.Name = " " }},
		{"bad status", "status", func(p *entity.Product) { p.Status = "sold" }},
		{"category not uuid", "category_id", func(p *entity.Product) { p.CategoryID = "x" }},
		{"too many options", "option_names", func(p *entity.Product) { p.OptionNames = []string{"a", "b", "c", "d"} }},
		{"duplicate option", "option_names[1]", func(p *entity.Product) { p.OptionNames = []string{"Ukuran", "ukuran"} }},
		{"no variants", "variants", func(p *entity.Product) { p.Variants = nil }},
		{"two variants without options", "variants", func(p *entity.Product) {
			p.OptionNames = nil
			p.Variants[0].Options, p.Variants[1].Options = nil, nil
		}},
		{"bad sku", "variants[0].sku", func(p *entity.Product) { p.Variants[0].SKU = "KP S" }},
		{"duplicate sku", "variants[1].sku", func(p *entity.Product) { p.Variants[1].SKU = "kp-s" }},
		{"missing option value", "variants[0].options", func(p *entity.Product) { p.Variants[0].Options = map[string]string{"Warna": "S"} }},
		{"same options", "variants[1].options", func(p *entity.Product) { p.Variants[1].Options = map[string]string{"Ukuran": "s"} }},
		{"zero price", "variants[0].price", func(p *entity.Product) { p.Variants[0].Price = decimal.Zero }},
		{"compare below price", "variants[1].compare_at_price", func(p *entity.Product) { p.Variants[1].CompareAtPrice = rpp(80000) }},
		{"zero weight", "variants[0].weight_gram", func(p *entity.Product) { p.Variants[0].WeightGram = 0 }},
		{"negative stock", "variants[0].initial_stock", func(p *entity.Product) { p.Variants[0].InitialStock = -1 }},
		{"active without active variant", "status", func(p *entity.Product) {
			p.Variants[0].IsActive, p.Variants[1].IsActive = false, false
		}},
		{"image not http", "images[0].url", func(p *entity.Product) { p.Images[0].URL = "javascript:alert(1)" }},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			p := shirt(utils.NewID())
			tc.mutate(&p)
			wantField(t, normalize(&p), tc.field)
		})
	}
}

func TestCreateRecordsInitialStock(t *testing.T) {
	uc, store, catID := newTestUsecase(t)
	out, err := uc.Create(context.Background(), "", shirt(catID))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(out.Variants) != 2 {
		t.Fatalf("variants = %d", len(out.Variants))
	}
	if len(store.opening) != 1 || !store.opening[0].Qty.Equal(decimal.NewFromInt(10)) {
		t.Fatalf("opening = %+v", store.opening)
	}
}

func TestVariantBarcode(t *testing.T) {
	uc, _, catID := newTestUsecase(t)
	ctx := context.Background()

	bad := shirt(catID)
	bad.Variants[0].Barcode = "12345"
	_, err := uc.Create(ctx, "", bad)
	wantCode(t, err, apperror.ValidationFailed)

	twice := shirt(catID)
	twice.Variants[0].Barcode = "8991234567890"
	twice.Variants[1].Barcode = "8991234567890"
	_, err = uc.Create(ctx, "", twice)
	wantCode(t, err, apperror.VariantBarcodeTaken)

	first := shirt(catID)
	first.Variants[0].Barcode = " 8991234567890 "
	out, err := uc.Create(ctx, "", first)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !slices.ContainsFunc(out.Variants, func(v entity.ProductVariant) bool { return v.Barcode == "8991234567890" }) {
		t.Fatalf("barcode not saved: %+v", out.Variants)
	}

	other := shirt(catID)
	other.Name = "Kaos Lain"
	for i := range other.Variants {
		other.Variants[i].SKU += "-X"
	}
	other.Variants[1].Barcode = "8991234567890"
	_, err = uc.Create(ctx, "", other)
	wantCode(t, err, apperror.VariantBarcodeTaken)
}

func TestCreateConflicts(t *testing.T) {
	uc, _, catID := newTestUsecase(t)
	if _, err := uc.Create(context.Background(), "", shirt(catID)); err != nil {
		t.Fatalf("create: %v", err)
	}

	_, err := uc.Create(context.Background(), "", shirt(catID))
	wantCode(t, err, apperror.ProductSlugTaken)

	other := shirt(catID)
	other.Name = "Kaos Lain"
	_, err = uc.Create(context.Background(), "", other)
	wantCode(t, err, apperror.VariantSKUTaken)

	missing := shirt(utils.NewID())
	missing.Name = "Tanpa Kategori"
	_, err = uc.Create(context.Background(), "", missing)
	wantField(t, err, "category_id")
}

func TestUpdateDiffsVariantsAndKeepsStock(t *testing.T) {
	uc, store, catID := newTestUsecase(t)
	created, err := uc.Create(context.Background(), "", shirt(catID))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var small, medium entity.ProductVariant
	for _, v := range created.Variants {
		if v.SKU == "KP-S" {
			small = v
		} else {
			medium = v
		}
	}

	// Keep S with a new price (stock untouched), drop M, add L reusing nothing.
	in := shirt(catID)
	in.ID = created.ID
	in.Variants = []entity.ProductVariant{
		{ID: small.ID, SKU: "KP-S", Options: map[string]string{"Ukuran": "S"}, Price: rp(70000), WeightGram: 200, IsActive: true, InitialStock: 999},
		{SKU: "KP-L", Options: map[string]string{"Ukuran": "L"}, Price: rp(85000), WeightGram: 240, IsActive: true, InitialStock: 3},
	}
	out, err := uc.Update(context.Background(), "", in)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(out.Variants) != 2 {
		t.Fatalf("variants = %d", len(out.Variants))
	}
	if _, ok := store.variants[medium.ID]; ok {
		t.Error("variant M should be deleted")
	}
	if got := store.variants[small.ID]; !got.Price.Equal(rp(70000)) || got.StockOnHand != 10 {
		t.Errorf("variant S = price %s stock %d, want 70000 and 10", got.Price, got.StockOnHand)
	}
	if len(store.opening) != 2 {
		t.Errorf("opening lines = %d, want initial S and initial L", len(store.opening))
	}
}

func TestUpdateRejectsForeignVariant(t *testing.T) {
	uc, _, catID := newTestUsecase(t)
	a, _ := uc.Create(context.Background(), "", shirt(catID))
	bIn := shirt(catID)
	bIn.Name = "Kaos B"
	for i := range bIn.Variants {
		bIn.Variants[i].SKU += "-B"
	}
	b, err := uc.Create(context.Background(), "", bIn)
	if err != nil {
		t.Fatalf("create b: %v", err)
	}

	in := shirt(catID)
	in.ID = b.ID
	in.Name = "Kaos B"
	in.Variants = in.Variants[:1]
	in.Variants[0].ID = a.Variants[0].ID
	in.Variants[0].SKU = "KP-S-B"
	_, err = uc.Update(context.Background(), "", in)
	wantField(t, err, "variants[0].id")
}

func TestGetPublicBySlugHidesInactive(t *testing.T) {
	uc, store, catID := newTestUsecase(t)
	in := shirt(catID)
	in.Variants[1].IsActive = false
	created, _ := uc.Create(context.Background(), "", in)

	p, err := uc.GetPublicBySlug(context.Background(), "kaos-polos")
	if err != nil || len(p.Variants) != 1 {
		t.Fatalf("public product: %v, variants %d", err, len(p.Variants))
	}

	draft := store.products[created.ID]
	draft.Status = entity.ProductDraft
	store.products[created.ID] = draft
	_, err = uc.GetPublicBySlug(context.Background(), "kaos-polos")
	wantCode(t, err, apperror.ProductNotFound)

	draft.Status = entity.ProductActive
	store.products[created.ID] = draft
	cat := store.categories[catID]
	cat.IsActive = false
	store.categories[catID] = cat
	_, err = uc.GetPublicBySlug(context.Background(), "kaos-polos")
	wantCode(t, err, apperror.ProductNotFound)
}

func TestPublicListUnknownCategory(t *testing.T) {
	uc, _, _ := newTestUsecase(t)
	_, err := uc.PublicList(context.Background(), "tidak-ada", entity.ProductFilter{})
	wantCode(t, err, apperror.CategoryNotFound)
	if _, err := uc.PublicList(context.Background(), "kaos", entity.ProductFilter{}); err != nil {
		t.Fatalf("known category: %v", err)
	}
}

func TestPublicListSort(t *testing.T) {
	uc, store, _ := newTestUsecase(t)
	cases := map[entity.ProductSort]entity.ProductSort{
		entity.SortDiscount: entity.SortDiscount,
		entity.SortPriceAsc: entity.SortPriceAsc,
		"":                  entity.SortNewest,
		"popular":           entity.SortNewest,
	}
	for in, want := range cases {
		if _, err := uc.PublicList(context.Background(), "", entity.ProductFilter{Sort: in, OnSale: true}); err != nil {
			t.Fatalf("sort %q: %v", in, err)
		}
		if got := store.lastFilter.Sort; got != want {
			t.Errorf("sort %q = %q, want %q", in, got, want)
		}
		if !store.lastFilter.OnSale || !store.lastFilter.PublicOnly {
			t.Errorf("sort %q: on_sale/public_only dropped: %+v", in, store.lastFilter)
		}
	}
}

func TestShopOnlyNeedsALink(t *testing.T) {
	uc, _, categoryID := newTestUsecase(t)
	p := shirt(categoryID)
	p.ShopOnly = true
	_, err := uc.Create(context.Background(), "", p)
	wantField(t, err, "shop_links.shopee")

	p = shirt(categoryID)
	p.ShopOnly = true
	p.ShopLinks = map[string]string{"shopee": "https://shopee.co.id/kaos-i.1.2"}
	if out, err := uc.Create(context.Background(), "", p); err != nil || !out.ShopOnly {
		t.Fatalf("with a link = %+v, %v", out, err)
	}

	_, err = uc.SetShopOnly(context.Background(), nil, true)
	wantField(t, err, "ids")
	_, err = uc.SetShopOnly(context.Background(), []string{"x"}, true)
	wantField(t, err, "ids")
}

func TestDeleteNotFound(t *testing.T) {
	uc, _, _ := newTestUsecase(t)
	wantCode(t, uc.Delete(context.Background(), utils.NewID()), apperror.ProductNotFound)
	wantCode(t, uc.Delete(context.Background(), "x"), apperror.ProductNotFound)
}

func TestLabelOrder(t *testing.T) {
	v := entity.ProductVariant{Options: map[string]string{"Warna": "Merah", "Ukuran": "M"}}
	if got := v.Label([]string{"Ukuran", "Warna"}); got != "M / Merah" {
		t.Errorf("label = %q", got)
	}
	if got := (entity.ProductVariant{}).Label(nil); got != "" {
		t.Errorf("default variant label = %q, want empty", got)
	}
}

func rp(v int64) decimal.Decimal { return decimal.NewFromInt(v) }

func rpp(v int64) *decimal.Decimal { d := rp(v); return &d }

func TestNormalizePriceDecimals(t *testing.T) {
	p := shirt("0195f6a0-0000-7000-8000-000000000001")
	p.Variants[0].Price = decimal.RequireFromString("75000.50")
	err := normalize(&p)
	var ae *apperror.AppError
	if !errors.As(err, &ae) || ae.Details["variants[0].price"] == "" {
		t.Fatalf("want variants[0].price error, got %v", err)
	}
	p = shirt("0195f6a0-0000-7000-8000-000000000001")
	p.Variants[0].Price = decimal.RequireFromString("75000.00")
	if err := normalize(&p); err != nil {
		t.Fatalf("75000.00 should be valid: %v", err)
	}
}

func TestNormalizeTranslations(t *testing.T) {
	p := shirt("0195f6a0-0000-7000-8000-000000000001")
	p.Translations = map[string]entity.ProductTranslation{
		"en": {Name: " Plain Tee ", Description: " Soft cotton. ", OptionNames: []string{" Size "}},
	}
	if err := normalize(&p); err != nil {
		t.Fatal(err)
	}
	got := p.Translations["en"]
	if got.Name != "Plain Tee" || got.Slug != "plain-tee" || got.Description != "Soft cotton." || got.OptionNames[0] != "Size" {
		t.Errorf("en = %+v", got)
	}

	cases := []struct {
		label, field string
		tr           entity.ProductTranslation
	}{
		{"description without name", "translations.en.name", entity.ProductTranslation{Description: "x"}},
		{"too many option names", "translations.en.option_names", entity.ProductTranslation{Name: "Tee", OptionNames: []string{"Size", "Color"}}},
		{"blank option name", "translations.en.option_names", entity.ProductTranslation{Name: "Tee", OptionNames: []string{"Size", " "}}},
	}
	for _, tc := range cases {
		p := shirt("0195f6a0-0000-7000-8000-000000000001")
		p.Translations = map[string]entity.ProductTranslation{"en": tc.tr}
		err := normalize(&p)
		var ae *apperror.AppError
		if !errors.As(err, &ae) || ae.Details[tc.field] == "" {
			t.Errorf("%s: want error on %s, got %v", tc.label, tc.field, err)
		}
	}

	// An empty translation is dropped.
	p = shirt("0195f6a0-0000-7000-8000-000000000001")
	p.Translations = map[string]entity.ProductTranslation{"en": {OptionNames: []string{""}}}
	if err := normalize(&p); err != nil || len(p.Translations) != 0 {
		t.Errorf("empty translation: err %v, kept %+v", err, p.Translations)
	}
}

func TestLocalizedRenamesOptions(t *testing.T) {
	p := entity.Product{
		Name: "Kaos", Slug: "kaos", Description: "Katun.",
		OptionNames: []string{"Ukuran", "Warna"},
		Category: &entity.CategoryRef{Name: "Pakaian", Slug: "pakaian",
			Translations: map[string]entity.CategoryTranslation{"en": {Name: "Clothing", Slug: "clothing"}}},
		Variants: []entity.ProductVariant{{Options: map[string]string{"Ukuran": "M", "Warna": "Hitam"}}},
		Translations: map[string]entity.ProductTranslation{
			"en": {Name: "Tee", Slug: "tee", OptionNames: []string{"Size", "Color"}},
		},
	}
	en := p.Localized("en")
	if en.Name != "Tee" || en.Slug != "tee" || en.Description != "Katun." {
		t.Errorf("en text = %q %q %q (description falls back to id)", en.Name, en.Slug, en.Description)
	}
	if en.Category.Name != "Clothing" || en.Category.Slug != "clothing" {
		t.Errorf("en category = %+v", en.Category)
	}
	if en.OptionNames[0] != "Size" || en.Variants[0].Options["Color"] != "Hitam" || en.Variants[0].Label(en.OptionNames) != "M / Hitam" {
		t.Errorf("en options = %v %v", en.OptionNames, en.Variants[0].Options)
	}
	// The original is untouched, and id is the original.
	if p.Variants[0].Options["Ukuran"] != "M" || p.Category.Name != "Pakaian" || p.Localized("id").Name != "Kaos" {
		t.Error("Localized changed the original")
	}
	if s := p.Slugs(); s["id"] != "kaos" || s["en"] != "tee" {
		t.Errorf("Slugs = %v", s)
	}
}

func TestSlugTakenAcrossLanguages(t *testing.T) {
	uc, _, cat := newTestUsecase(t)
	first := shirt(cat)
	first.Translations = map[string]entity.ProductTranslation{"en": {Name: "Plain Tee"}}
	if _, err := uc.Create(context.Background(), "", first); err != nil {
		t.Fatal(err)
	}

	other := shirt(cat)
	other.Name = "Plain Tee"
	for i := range other.Variants {
		other.Variants[i].SKU += "-2"
	}
	_, err := uc.Create(context.Background(), "", other)
	var ae *apperror.AppError
	if !errors.As(err, &ae) || ae.BizCode != apperror.ProductSlugTaken || ae.Details["slug"] != "taken" {
		t.Errorf("want PRODUCT_SLUG_TAKEN on slug, got %v", err)
	}
}

func TestStockSettingsLockOnceStockMoved(t *testing.T) {
	uc, store, catID := newTestUsecase(t)
	created, err := uc.Create(context.Background(), "", shirt(catID))
	if err != nil {
		t.Fatal(err)
	}
	if created.CostMethod != entity.CostAverage {
		t.Errorf("cost method = %q, want average", created.CostMethod)
	}
	in := shirt(catID)
	in.ID = created.ID
	in.Variants = nil
	for _, v := range created.Variants {
		v.InitialStock = 0
		in.Variants = append(in.Variants, v)
	}
	in.CostMethod = entity.CostFIFO
	if _, err := uc.Update(context.Background(), "", in); err != nil {
		t.Fatalf("change before movements: %v", err)
	}
	store.moved[created.ID] = true
	in.CostMethod = entity.CostAverage
	_, err = uc.Update(context.Background(), "", in)
	wantCode(t, err, apperror.CostMethodLocked)
}

func TestStockSettingsValidation(t *testing.T) {
	uc, _, catID := newTestUsecase(t)
	lot := shirt(catID)
	lot.IsLotTracked = true
	_, err := uc.Create(context.Background(), "", lot)
	wantField(t, err, "variants[0].initial_stock")

	bad := shirt(catID)
	bad.CostMethod = "lifo"
	_, err = uc.Create(context.Background(), "", bad)
	wantField(t, err, "cost_method")

	units := shirt(catID)
	units.Variants[0].Units = []entity.VariantUnit{{UnitID: utils.NewID(), Factor: decimal.NewFromInt(1)}}
	_, err = uc.Create(context.Background(), "", units)
	wantField(t, err, "variants[0].units[0].factor")
}
