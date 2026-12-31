// Package importer runs CSV imports of master data (RFC 0024): a preview does
// everything in one transaction and takes it back, an import saves each record
// in a transaction of its own, so locks are held as briefly as in the forms.
package importer

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/csvfile"
	"sa-ecommerce/server/internal/ports/usecase"
)

// Internal is the reason of rows that were not reached because the server failed.
const Internal = "internal"

// Problem is a cell that cannot be used.
type Problem struct{ Column, Reason string }

func (p *Problem) Error() string { return p.Column + ": " + p.Reason }

// Bad is a Problem as an error, nil without a reason.
func Bad(column, reason string) error {
	if reason == "" {
		return nil
	}
	return &Problem{Column: column, Reason: reason}
}

var errPreview = errors.New("preview")

// Run saves n records one by one with save; a record that fails is undone
// alone. failed gets every business error; an unexpected one stops a preview,
// and fails the rest of an import, whose saved records stay.
func Run(ctx context.Context, tm usecase.TransactionManager, commit bool, n int,
	save func(tx *gorm.DB, i int) error, failed func(i int, err error),
) error {
	if commit {
		for i := range n {
			err := tm.WithTransaction(ctx, func(tx *gorm.DB) error { return save(tx, i) })
			if Unexpected(err) {
				for ; i < n; i++ {
					failed(i, &Problem{Reason: Internal})
				}
				return nil
			}
			if err != nil {
				failed(i, err)
			}
		}
		return nil
	}
	err := tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		for i := range n {
			// Inside a transaction this is a savepoint.
			err := tx.Transaction(func(tx *gorm.DB) error { return save(tx, i) })
			if Unexpected(err) {
				return err
			}
			if err != nil {
				failed(i, err)
			}
		}
		return errPreview
	})
	if errors.Is(err, errPreview) {
		return nil
	}
	return err
}

// Unexpected is an error that is not about the row.
func Unexpected(err error) bool {
	var p *Problem
	return err != nil && !errors.As(err, &p) && apperror.Unexpected(err)
}

// Check finds what is wrong with a line before its values are read.
func Check(r csvfile.Row) error {
	if r.TooLong {
		return &Problem{Reason: csvfile.TooManyCell}
	}
	if c := r.Damaged(); c != "" {
		return &Problem{Column: c, Reason: csvfile.Shortened}
	}
	return nil
}

// Explain turns a save error into the column and reason of a row. columns maps
// the field of the form ("category_id") to the column of the file.
func Explain(err error, columns map[string]string) (column, reason string) {
	var p *Problem
	if errors.As(err, &p) {
		return p.Column, p.Reason
	}
	var ae *apperror.AppError
	if !errors.As(err, &ae) {
		return "", Internal
	}
	switch ae.BizCode {
	case apperror.BatchRequired:
		return "batch_code", "batch_required"
	case apperror.BatchExpiryMismatch:
		return "expiry_date", "batch_expiry"
	}
	field := Field(err)
	return Column(field, columns), reasonOf(ae.Details[field])
}

// Field is the form field an error is about. There is one detail in practice;
// the smallest keeps the answer steady.
func Field(err error) string {
	var ae *apperror.AppError
	if !errors.As(err, &ae) || len(ae.Details) == 0 {
		return ""
	}
	return slices.Min(slices.Collect(maps.Keys(ae.Details)))
}

// Column maps variants[2].price to price, or to what columns calls it.
func Column(field string, columns map[string]string) string {
	if c, ok := columns[field]; ok {
		return c
	}
	if i := strings.Index(field, "]."); i >= 0 {
		field = field[i+2:]
	} else if i := strings.IndexByte(field, '['); i >= 0 {
		field = field[:i]
	}
	if c, ok := columns[field]; ok {
		return c
	}
	return field
}

func reasonOf(detail string) string {
	switch {
	case detail == "taken":
		return csvfile.Taken
	case detail == "locked":
		return csvfile.Locked
	case detail == "not found":
		return csvfile.NotFound
	case strings.HasPrefix(detail, "duplicate"), strings.HasPrefix(detail, "two variants"):
		return csvfile.Duplicate
	}
	return csvfile.Wrong
}

// Columns lists the names of a template.
func Columns(t entity.ImportTemplate) []string {
	out := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		out[i] = c.Name
	}
	return out
}

// Cols makes columns from names; a * marks a required one.
func Cols(names ...string) []entity.ImportColumn {
	out := make([]entity.ImportColumn, len(names))
	for i, n := range names {
		name, required := strings.CutSuffix(n, "*")
		out[i] = entity.ImportColumn{Name: name, Required: required}
	}
	return out
}

// Categories finds categories by what people write: a name or a slug.
type Categories struct {
	byID   map[string]entity.Category
	bySlug map[string]string
	byName map[string][]string
}

func NewCategories(list []entity.Category) *Categories {
	c := &Categories{byID: map[string]entity.Category{}, bySlug: map[string]string{}, byName: map[string][]string{}}
	for _, x := range list {
		c.Put(x)
	}
	return c
}

// Put adds a category, or replaces the one with its id.
func (c *Categories) Put(x entity.Category) {
	if old, ok := c.byID[x.ID]; ok {
		delete(c.bySlug, old.Slug)
		name := strings.ToLower(old.Name)
		c.byName[name] = slices.DeleteFunc(c.byName[name], func(id string) bool { return id == x.ID })
	}
	c.byID[x.ID] = x
	c.bySlug[x.Slug] = x.ID
	name := strings.ToLower(x.Name)
	c.byName[name] = append(c.byName[name], x.ID)
}

// BySlug is nil when no category has the slug.
func (c *Categories) BySlug(slug string) *entity.Category {
	if id, ok := c.bySlug[slug]; ok {
		x := c.byID[id]
		return &x
	}
	return nil
}

// Find takes a slug or a name; two categories with the name need the slug.
func (c *Categories) Find(s string) (*entity.Category, string) {
	s = strings.ToLower(strings.TrimSpace(s))
	if x := c.BySlug(s); x != nil {
		return x, ""
	}
	switch ids := c.byName[s]; len(ids) {
	case 0:
		return nil, csvfile.NotFound
	case 1:
		x := c.byID[ids[0]]
		return &x, ""
	}
	return nil, "ambiguous_name"
}
