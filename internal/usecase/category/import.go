package category

import (
	"context"
	"maps"
	"math"
	"strconv"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/csvfile"
	"sa-ecommerce/server/internal/pkg/slug"
	"sa-ecommerce/server/internal/usecase/importer"
)

func (u *Usecase) ImportTemplate() entity.ImportTemplate {
	return entity.ImportTemplate{
		Columns: importer.Cols("name*", "parent", "name_en", "slug", "sort_order", "is_active"),
		Rows: [][]string{
			{"Minuman", "", "Drinks", "", "1", "ya"},
			{"Kopi", "Minuman", "Coffee", "", "1", "ya"},
		},
	}
}

var importColumns = map[string]string{"parent_id": "parent", "translations.en.name": "name_en", "translations.en.slug": "name_en"}

// Import adds categories and changes those that exist, matched by slug or
// name. A parent is an existing category or a line above. Empty cells leave a
// category as it is.
func (u *Usecase) Import(ctx context.Context, data []byte, commit bool) (*entity.ImportResult, error) {
	t := u.ImportTemplate()
	f, err := csvfile.Read(data, "name")
	if err != nil {
		return nil, err
	}
	all, err := u.categories.FindAll(ctx, entity.CategoryFilter{Page: 1, Limit: math.MaxInt32})
	if err != nil {
		return nil, internal(ctx, "failed to list categories", err)
	}
	known := importer.NewCategories(all.Items)

	res := &entity.ImportResult{Rows: make([]entity.ImportRow, 0, len(f.Rows)), Ignored: f.Unknown(importer.Columns(t)), Saved: commit}
	seen := map[string]bool{}
	rows := make([]entity.ImportRow, len(f.Rows))
	err = importer.Run(ctx, u.tm, commit, len(f.Rows), func(tx *gorm.DB, i int) error {
		r := f.Rows[i]
		row := &rows[i]
		*row = entity.ImportRow{Line: r.Line, Name: r.Get("name"), Code: r.Get("slug"), Values: map[string]string{"parent": r.Get("parent")}}
		c, create, err := importCategory(r, known)
		if err != nil {
			return err
		}
		if err := normalize(c); err != nil {
			return err
		}
		if seen[c.Slug] {
			return importer.Bad("name", csvfile.Duplicate)
		}
		if err := u.saveTx(ctx, tx, c, create); err != nil {
			return err
		}
		seen[c.Slug] = true
		known.Put(*c)
		row.Code, row.Status = c.Slug, entity.ImportUpdate
		if create {
			row.Status = entity.ImportNew
		}
		return nil
	}, func(i int, err error) {
		rows[i].Line, rows[i].Status = f.Rows[i].Line, entity.ImportError
		rows[i].Name = f.Rows[i].Get("name")
		rows[i].Column, rows[i].Reason = importer.Explain(err, importColumns)
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		res.Add(row)
	}
	return res, nil
}

// importCategory reads a line over the category it names, if there is one.
func importCategory(r csvfile.Row, known *importer.Categories) (*entity.Category, bool, error) {
	if err := importer.Check(r); err != nil {
		return nil, false, err
	}
	name := r.Get("name")
	if name == "" {
		return nil, false, importer.Bad("name", csvfile.Required)
	}
	var cur *entity.Category
	if s := r.Get("slug"); s != "" {
		cur = known.BySlug(slug.Make(s))
	} else {
		var reason string
		if cur, reason = known.Find(name); reason != "" && reason != csvfile.NotFound {
			return nil, false, importer.Bad("name", reason)
		}
		if cur == nil {
			cur = known.BySlug(slug.Make(name))
		}
	}
	create := cur == nil
	if create {
		cur = &entity.Category{IsActive: true, Slug: r.Get("slug")}
	}
	c := *cur
	c.Name = name
	if p := r.Get("parent"); p != "" {
		parent, reason := known.Find(p)
		if reason != "" {
			return nil, false, importer.Bad("parent", reason)
		}
		c.ParentID = &parent.ID
	}
	if en := r.Get("name_en"); en != "" {
		c.Translations = maps.Clone(c.Translations)
		if c.Translations == nil {
			c.Translations = map[string]entity.CategoryTranslation{}
		}
		c.Translations["en"] = entity.CategoryTranslation{Name: en, Slug: c.Translations["en"].Slug}
	}
	if s := r.Get("sort_order"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || n > 1_000_000 {
			return nil, false, importer.Bad("sort_order", csvfile.NotNumber)
		}
		c.SortOrder = n
	}
	if s := r.Get("is_active"); s != "" {
		var reason string
		if c.IsActive, reason = csvfile.Bool(s); reason != "" {
			return nil, false, importer.Bad("is_active", reason)
		}
	}
	return &c, create, nil
}
