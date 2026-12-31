package product

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/csvfile"
	"sa-ecommerce/server/internal/pkg/slug"
	"sa-ecommerce/server/internal/usecase/importer"
)

func (u *Usecase) ImportTemplate() entity.ImportTemplate {
	return entity.ImportTemplate{
		Columns: importer.Cols("sku*", "name*", "category*", "price*", "weight_gram*", "compare_at_price", "barcode", "unit",
			"option1_name", "option1_value", "option2_name", "option2_value", "option3_name", "option3_value",
			"initial_stock", "initial_cost", "min_stock_qty", "cost_method", "is_lot_tracked", "status",
			"description", "name_en", "description_en", "is_active"),
		Rows: [][]string{
			{"KOPI-250", "Kopi Bubuk 250 g", "Kopi", "45000", "270", "", "", "PCS", "", "", "", "", "", "", "20", "30000", "5",
				"average", "tidak", "draft", "Kopi bubuk robusta", "Ground Coffee 250 g", "Robusta ground coffee", "ya"},
			{"KAOS-HTM-M", "Kaos Polos", "Kaos", "75000", "200", "99000", "", "PCS", "Warna", "Hitam", "Ukuran", "M", "", "",
				"10", "40000", "", "", "", "draft", "", "", "", "ya"},
			{"KAOS-HTM-L", "Kaos Polos", "", "75000", "200", "99000", "", "PCS", "Warna", "Hitam", "Ukuran", "L", "", "",
				"10", "40000", "", "", "", "", "", "", "", "ya"},
		},
	}
}

var importColumns = map[string]string{
	"category_id": "category", "slug": "name", "translations.en.name": "name_en", "translations.en.slug": "name_en",
	"translations.en.description": "description_en", "unit_id": "unit", "options": "option1_value", "option_names": "option1_name",
	"variants": "sku",
}

// importGroup is the lines of one product.
type importGroup struct{ rows []int }

// groupRows puts lines with the same name together; a line without a name
// belongs to the product above it.
func groupRows(rows []csvfile.Row) []importGroup {
	var out []importGroup
	at := map[string]int{}
	for i, r := range rows {
		name := strings.ToLower(strings.Join(strings.Fields(r.Get("name")), " "))
		if name == "" && len(out) > 0 {
			last := &out[len(out)-1]
			last.rows = append(last.rows, i)
			continue
		}
		if g, ok := at[name]; ok {
			out[g].rows = append(out[g].rows, i)
			continue
		}
		at[name] = len(out)
		out = append(out, importGroup{rows: []int{i}})
	}
	return out
}

// rowError is a problem of one line of a product.
type rowError struct {
	row int
	err error
}

func (e *rowError) Error() string { return e.err.Error() }
func (e *rowError) Unwrap() error { return e.err }

// Import adds products and changes those that have one of the SKUs. A product
// is saved as a whole or not at all. Empty cells, variants that are not in the
// file and pictures stay as they are; stock only starts with new variants.
func (u *Usecase) Import(ctx context.Context, actor string, data []byte, commit bool) (*entity.ImportResult, error) {
	f, err := csvfile.Read(data, "sku", "name")
	if err != nil {
		return nil, err
	}
	cats, err := u.categories.FindAll(ctx, entity.CategoryFilter{Page: 1, Limit: math.MaxInt32})
	if err != nil {
		return nil, internal(ctx, "failed to list categories", err)
	}
	units, err := u.products.UnitIDs(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to list units", err)
	}
	x := &productImport{u: u, file: f, categories: importer.NewCategories(cats.Items), units: units,
		rows: make([]entity.ImportRow, len(f.Rows)), seen: map[string]bool{}}
	for i, r := range f.Rows {
		x.rows[i] = entity.ImportRow{Line: r.Line, Code: r.Get("sku"), Name: r.Get("name"), Values: map[string]string{}}
	}

	groups := groupRows(f.Rows)
	err = importer.Run(ctx, u.tm, commit, len(groups), func(tx *gorm.DB, i int) error {
		opening, err := x.save(ctx, tx, groups[i])
		if err != nil || !commit {
			return err
		}
		return u.opening.PostOpening(ctx, tx, actor, opening)
	}, func(i int, err error) { x.fail(groups[i], err) })
	if err != nil {
		return nil, err
	}
	res := &entity.ImportResult{Ignored: f.Unknown(importer.Columns(u.ImportTemplate())), Saved: commit}
	for _, row := range x.rows {
		res.Add(row)
	}
	return res, nil
}

type productImport struct {
	u          *Usecase
	file       *csvfile.File
	categories *importer.Categories
	units      map[string]string
	rows       []entity.ImportRow
	// seen are the SKUs of the lines above.
	seen map[string]bool
}

// fail marks the line with the problem, and the others of its product as not saved.
func (x *productImport) fail(g importGroup, err error) {
	bad := g.rows[0]
	var re *rowError
	if errors.As(err, &re) {
		bad = re.row
	}
	for _, i := range g.rows {
		row := &x.rows[i]
		row.Status, row.Note, row.Column, row.Reason = entity.ImportError, "", "", "same_product"
		if i == bad {
			row.Column, row.Reason = importer.Explain(err, importColumns)
		}
	}
}

func (x *productImport) save(ctx context.Context, tx *gorm.DB, g importGroup) ([]entity.StockLineInput, error) {
	skus := make([]string, 0, len(g.rows))
	for _, i := range g.rows {
		r := x.file.Rows[i]
		if err := importer.Check(r); err != nil {
			return nil, &rowError{i, err}
		}
		sku := r.Get("sku")
		if sku == "" {
			return nil, &rowError{i, importer.Bad("sku", csvfile.Required)}
		}
		if x.seen[sku] || slices.Contains(skus, sku) {
			return nil, &rowError{i, importer.Bad("sku", csvfile.Duplicate)}
		}
		skus = append(skus, sku)
	}
	p, err := x.find(ctx, tx, g, skus)
	if err != nil {
		return nil, err
	}
	create := p == nil
	if create {
		p = &entity.Product{}
	}
	if err := x.header(p, g); err != nil {
		return nil, err
	}
	if err := x.options(p, g, create); err != nil {
		return nil, err
	}

	// lineOf is the line of the file each variant comes from.
	lineOf := map[int]int{}
	for k, i := range g.rows {
		at := slices.IndexFunc(p.Variants, func(v entity.ProductVariant) bool { return v.SKU == skus[k] })
		isNew := at < 0
		if isNew {
			if !create && len(p.OptionNames) == 0 {
				return nil, &rowError{i, importer.Bad("name", "name_exists")}
			}
			at = len(p.Variants)
			p.Variants = append(p.Variants, entity.ProductVariant{SKU: skus[k], IsActive: true})
		}
		lineOf[at] = i
		x.rows[i].Status, x.rows[i].Name = entity.ImportUpdate, p.Name
		if isNew {
			x.rows[i].Status = entity.ImportNew
		}
		if err := x.variant(&p.Variants[at], p.OptionNames, i, isNew); err != nil {
			return nil, &rowError{i, err}
		}
	}

	if err := normalize(p); err != nil {
		return nil, x.locate(err, lineOf, g)
	}
	opening, err := x.u.saveTx(ctx, tx, p, create)
	if err != nil {
		return nil, x.locate(err, lineOf, g)
	}
	for _, sku := range skus {
		x.seen[sku] = true
	}
	return opening, nil
}

// locate puts an error about variants[2] on the line that variant comes from.
func (x *productImport) locate(err error, lineOf map[int]int, g importGroup) error {
	if importer.Unexpected(err) {
		return err
	}
	for at, line := range lineOf {
		if strings.HasPrefix(importer.Field(err), fmt.Sprintf("variants[%d]", at)) {
			return &rowError{line, err}
		}
	}
	return &rowError{g.rows[0], err}
}

// find is the product that has the SKUs, or else the name; nil for a new one.
func (x *productImport) find(ctx context.Context, tx *gorm.DB, g importGroup, skus []string) (*entity.Product, error) {
	owners, err := x.u.products.ProductsBySKU(ctx, tx, skus)
	if err != nil {
		return nil, internal(ctx, "failed to read products", err)
	}
	id := ""
	for k, sku := range skus {
		switch owner := owners[sku]; {
		case owner == "":
		case id == "":
			id = owner
		case id != owner:
			return nil, &rowError{g.rows[k], importer.Bad("sku", "other_product")}
		}
	}
	if id == "" {
		if id, err = x.u.products.IDBySlug(ctx, tx, slug.Make(x.first(g, "name"))); err != nil {
			return nil, internal(ctx, "failed to read products", err)
		}
	}
	if id == "" {
		return nil, nil
	}
	p, err := x.u.products.FindByID(ctx, id, tx)
	if err != nil {
		return nil, internal(ctx, "failed to read product", err)
	}
	return p, nil
}

// first is the first value a product's lines have in a column.
func (x *productImport) first(g importGroup, column string) string {
	for _, i := range g.rows {
		if v := x.file.Rows[i].Get(column); v != "" {
			return v
		}
	}
	return ""
}

// header reads what the lines of a product share.
func (x *productImport) header(p *entity.Product, g importGroup) error {
	name := x.first(g, "name")
	if name == "" {
		return importer.Bad("name", csvfile.Required)
	}
	p.Name = name
	if v := x.first(g, "category"); v != "" {
		c, reason := x.categories.Find(v)
		if reason != "" {
			return importer.Bad("category", reason)
		}
		p.CategoryID = c.ID
	} else if p.CategoryID == "" {
		return importer.Bad("category", csvfile.Required)
	}
	if v := x.first(g, "description"); v != "" {
		p.Description = v
	}
	if v := x.first(g, "status"); v != "" {
		p.Status = entity.ProductStatus(strings.ToLower(v))
	}
	if v := x.first(g, "cost_method"); v != "" {
		p.CostMethod = entity.CostMethod(strings.ToLower(v))
	}
	if v := x.first(g, "is_lot_tracked"); v != "" {
		yes, reason := csvfile.Bool(v)
		if reason != "" {
			return importer.Bad("is_lot_tracked", reason)
		}
		p.IsLotTracked = yes
	}
	if v := x.first(g, "min_stock_qty"); v != "" {
		q, reason := csvfile.Quantity(v)
		if reason != "" {
			return importer.Bad("min_stock_qty", reason)
		}
		p.MinStockQty = &q
	}
	nameEN, descriptionEN := x.first(g, "name_en"), x.first(g, "description_en")
	if nameEN != "" || descriptionEN != "" {
		p.Translations = maps.Clone(p.Translations)
		if p.Translations == nil {
			p.Translations = map[string]entity.ProductTranslation{}
		}
		t := p.Translations["en"]
		if nameEN != "" {
			t.Name = nameEN
		}
		if descriptionEN != "" {
			t.Description = descriptionEN
		}
		p.Translations["en"] = t
	}
	return nil
}

func optionColumn(n int, part string) string { return fmt.Sprintf("option%d_%s", n+1, part) }

// options sets a new product's option names; those of an existing one must stay.
func (x *productImport) options(p *entity.Product, g importGroup, create bool) error {
	var names []string
	for n := range maxOptions {
		if v := x.first(g, optionColumn(n, "name")); v != "" {
			if len(names) != n {
				return importer.Bad(optionColumn(n-1, "name"), csvfile.Required)
			}
			names = append(names, v)
		}
	}
	if create {
		p.OptionNames = names
		if len(names) == 0 && len(g.rows) > 1 {
			return &rowError{g.rows[1], importer.Bad("option1_name", csvfile.Required)}
		}
		return nil
	}
	if len(names) > 0 && !slices.EqualFunc(names, p.OptionNames, strings.EqualFold) {
		return importer.Bad("option1_name", "options_differ")
	}
	return nil
}

func (x *productImport) variant(v *entity.ProductVariant, options []string, i int, isNew bool) error {
	r, row := x.file.Rows[i], &x.rows[i]
	if s := r.Get("price"); s != "" {
		d, reason := csvfile.Money(s)
		if reason != "" {
			return importer.Bad("price", reason)
		}
		v.Price = d
		row.Values["price"] = d.String()
	} else if isNew {
		return importer.Bad("price", csvfile.Required)
	}
	if s := r.Get("compare_at_price"); s != "" {
		d, reason := csvfile.Money(s)
		if reason != "" {
			return importer.Bad("compare_at_price", reason)
		}
		v.CompareAtPrice = &d
	}
	if s := r.Get("weight_gram"); s != "" {
		d, reason := csvfile.Money(s)
		if reason != "" || !d.IsInteger() || d.GreaterThan(decimal.NewFromInt(maxWeightGram)) {
			return importer.Bad("weight_gram", csvfile.Wrong)
		}
		v.WeightGram = int(d.IntPart())
	} else if isNew {
		return importer.Bad("weight_gram", csvfile.Required)
	}
	if s := r.Get("barcode"); s != "" {
		v.Barcode = s
	}
	if s := r.Get("unit"); s != "" {
		id, ok := x.units[strings.ToUpper(s)]
		if !ok {
			return importer.Bad("unit", csvfile.NotFound)
		}
		v.UnitID = id
	}
	if s := r.Get("is_active"); s != "" {
		yes, reason := csvfile.Bool(s)
		if reason != "" {
			return importer.Bad("is_active", reason)
		}
		v.IsActive = yes
	}

	values := map[string]string{}
	for n, name := range options {
		value := r.Get(optionColumn(n, "value"))
		if value == "" {
			value = v.Options[name]
		}
		if value == "" {
			return importer.Bad(optionColumn(n, "value"), csvfile.Required)
		}
		values[name] = value
	}
	for n := len(options); n < maxOptions; n++ {
		if r.Get(optionColumn(n, "value")) != "" {
			return importer.Bad(optionColumn(n, "name"), csvfile.Required)
		}
	}
	v.Options = values

	if s := r.Get("initial_stock"); s != "" {
		if !isNew {
			row.Note = "stock_skipped"
			return nil
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || n > maxStock {
			return importer.Bad("initial_stock", csvfile.Wrong)
		}
		v.InitialStock = n
		row.Values["initial_stock"] = strconv.Itoa(n)
	}
	if s := r.Get("initial_cost"); s != "" && isNew {
		d, reason := csvfile.Money(s)
		if reason != "" {
			return importer.Bad("initial_cost", reason)
		}
		v.InitialCost = &d
		row.Values["initial_cost"] = d.String()
	}
	return nil
}
