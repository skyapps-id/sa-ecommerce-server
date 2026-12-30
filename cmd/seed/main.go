// Command seed fills a development database with a sample catalog: categories,
// products with variants and stock, and product photos.
//
//	go run ./cmd/seed
//
// It goes through the usecases, so every rule the admin API applies holds, and
// it is safe to run again: a category or product whose name already exists is
// skipped. Photos are downloaded once from the public DummyJSON demo CDN and
// stored like an admin upload; a photo that fails to download is left out.
// Development only: the photos are demo assets, not licensed for a real store.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/logger"
)

const imageBase = "https://cdn.dummyjson.com/product-images/"

func main() {
	cfg := config.Load()
	logger.Init(os.Stderr, cfg.LogLevel)
	db, err := driver.NewPostgresDB(cfg.DatabaseURL(), cfg.DB.LogLevel)
	if err != nil {
		fail(fmt.Errorf("connect database: %w", err))
	}
	ctn, err := container.New(cfg, db)
	if err != nil {
		fail(err)
	}
	s := seeder{ctx: context.Background(), db: db, ctn: ctn, http: &http.Client{Timeout: 20 * time.Second}}

	catIDs := map[string]string{}
	for _, c := range categories {
		id, created, err := s.category(c, catIDs)
		if err != nil {
			fail(fmt.Errorf("category %q: %w", c.name, err))
		}
		catIDs[c.name] = id
		s.report("category", c.name, created)
	}

	for i, p := range products {
		created, err := s.product(i, p, catIDs[p.category])
		if err != nil {
			fail(fmt.Errorf("product %q: %w", p.name, err))
		}
		s.report("product", p.name, created)
	}
	fmt.Printf("done: %d categories and %d products created, %d already there\n", s.newCats, s.newProducts, s.skipped)
}

type seeder struct {
	ctx  context.Context
	db   *gorm.DB
	ctn  *container.Container
	http *http.Client

	newCats, newProducts, skipped int
}

func (s *seeder) report(kind, name string, created bool) {
	switch {
	case !created:
		s.skipped++
	case kind == "category":
		s.newCats++
		fmt.Println("+ category", name)
	default:
		s.newProducts++
		fmt.Println("+ product ", name)
	}
}

// existing returns the id of the row in table with this name, or "".
func (s *seeder) existing(table, name string) (string, error) {
	var id string
	err := s.db.WithContext(s.ctx).Raw("SELECT id::text FROM "+table+" WHERE name = ? LIMIT 1", name).Scan(&id).Error
	return id, err
}

func (s *seeder) category(c category, ids map[string]string) (string, bool, error) {
	if id, err := s.existing("categories", c.name); err != nil || id != "" {
		return id, false, err
	}
	in := entity.Category{
		Name:         c.name,
		IsActive:     true,
		SortOrder:    c.sort,
		Translations: map[string]entity.CategoryTranslation{"en": {Name: c.en}},
		Specs:        specs(c.specs, c.highlights),
	}
	if c.parent != "" {
		parent, ok := ids[c.parent]
		if !ok {
			return "", false, fmt.Errorf("parent %q is not seeded before it", c.parent)
		}
		in.ParentID = &parent
	}
	out, err := s.ctn.CategoryUsecase.Create(s.ctx, in)
	if err != nil {
		return "", false, err
	}
	return out.ID, true, nil
}

func (s *seeder) product(n int, p product, categoryID string) (bool, error) {
	if categoryID == "" {
		return false, fmt.Errorf("unknown category %q", p.category)
	}
	if id, err := s.existing("products", p.name); err != nil || id != "" {
		return false, err
	}

	in := entity.Product{
		CategoryID:  categoryID,
		Name:        p.name,
		Description: p.desc,
		Status:      p.status,
		OptionNames: p.options,
		Translations: map[string]entity.ProductTranslation{
			"en": {Name: p.en, Description: p.descEN, OptionNames: p.optionsEN},
		},
		Specs: specs(p.specs, p.highlights),
	}
	if in.Status == "" {
		in.Status = entity.ProductActive
	}
	for i, opts := range combinations(p.options, p.values) {
		v := entity.ProductVariant{
			SKU:          fmt.Sprintf("%s-%03d-%d", p.sku, n+1, i+1),
			Options:      opts,
			Price:        decimal.NewFromInt(p.price),
			WeightGram:   p.weight,
			IsActive:     true,
			InitialStock: p.stock[i%len(p.stock)],
		}
		// Seeded goods cost 60% of the price, so margins and stock value look real.
		cost := v.Price.Mul(decimal.NewFromFloat(0.6)).Round(0)
		v.InitialCost = &cost
		if p.compare > 0 {
			c := v.Price.Add(decimal.NewFromInt(p.compare))
			v.CompareAtPrice = &c
		}
		in.Variants = append(in.Variants, v)
	}
	for i := 1; i <= p.photos; i++ {
		url, err := s.photo(fmt.Sprintf("%s%s/%d.webp", imageBase, p.image, i))
		if err != nil {
			fmt.Fprintf(os.Stderr, "  photo %d of %q skipped: %v\n", i, p.name, err)
			continue
		}
		in.Images = append(in.Images, entity.ProductImage{URL: url, Alt: p.name})
	}

	_, err := s.ctn.ProductUsecase.Create(s.ctx, "", in)
	return err == nil, err
}

// specs reads rows of name, English name, value and English value.
func specs(rows [][]string, highlights []string) []entity.Spec {
	out := make([]entity.Spec, len(rows))
	for i, r := range rows {
		r = append(slices.Clone(r), "", "", "")
		out[i] = entity.Spec{Name: r[0], Value: r[2], IsHighlight: slices.Contains(highlights, r[0]),
			Translations: map[string]entity.SpecText{"en": {Name: r[1], Value: r[3]}}}
	}
	return out
}

// photo downloads one image and stores it the way an admin upload is stored.
func (s *seeder) photo(url string) (string, error) {
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	res, err := s.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errors.New(res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 5<<20))
	if err != nil {
		return "", err
	}
	return s.ctn.MediaUsecase.UploadImage(s.ctx, data)
}

// combinations lists every set of option values, the last option changing
// fastest: Ukuran S/Hitam, S/Putih, M/Hitam, ...
func combinations(names []string, values [][]string) []map[string]string {
	out := []map[string]string{{}}
	for i, name := range names {
		var next []map[string]string
		for _, base := range out {
			for _, v := range values[i] {
				m := make(map[string]string, len(base)+1)
				for k, bv := range base {
					m[k] = bv
				}
				m[name] = v
				next = append(next, m)
			}
		}
		out = next
	}
	return out
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "seed:", err)
	os.Exit(1)
}
