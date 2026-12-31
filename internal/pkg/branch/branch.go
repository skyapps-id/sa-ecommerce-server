// Package branch carries which branches a request may reach (RFC 0027 §6).
// The admin middleware puts a Scope in the context and every repository asks
// this package, so no query decides for itself. A context without a Scope is
// the server's own work or a shopper's: nothing is held back.
package branch

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Scope is what one admin may reach.
type Scope struct {
	// All is every branch and what belongs to the company itself.
	All bool
	// IDs are the branches of someone without All; none is no access.
	IDs []string
	// Selected narrows the lists to one branch; it gives no right of its own.
	Selected string
}

type key struct{}

// With returns ctx limited to s.
func With(ctx context.Context, s Scope) context.Context { return context.WithValue(ctx, key{}, s) }

// Everywhere lifts the limit, for work a request sets off beyond the branch it
// was allowed in: the other orders of a checkout, say.
func Everywhere(ctx context.Context) context.Context { return With(ctx, Scope{All: true}) }

// From is the scope of ctx: everything when none was set.
func From(ctx context.Context) Scope {
	if s, ok := ctx.Value(key{}).(Scope); ok {
		return s
	}
	return Scope{All: true}
}

// Allows is true when the admin may work in branch id; "" is the company.
func Allows(ctx context.Context, id string) bool {
	s := From(ctx)
	return s.All || id != "" && slices.Contains(s.IDs, id)
}

// Shows is true when a list may hold a row of branch id.
func Shows(ctx context.Context, id string) bool {
	s := From(ctx)
	return Allows(ctx, id) && (s.Selected == "" || s.Selected == id)
}

// Company is true when the admin may touch what every branch shares.
func Company(ctx context.Context) bool { return From(ctx).All }

// Cond is the SQL that keeps the rows a list may show; col is their branch.
func Cond(ctx context.Context, col string) string {
	if s := From(ctx); s.Selected != "" {
		if !Allows(ctx, s.Selected) {
			return "FALSE"
		}
		return in(col, []string{s.Selected})
	}
	return OwnedCond(ctx, col)
}

// OrCompany is a condition of this package, also met by what belongs to the
// company: a bank account every branch pays from.
func OrCompany(cond, col string) string { return "(" + col + " IS NULL OR " + cond + ")" }

// Default is the branch new work goes to when nobody names one; "" is the head
// office.
func Default(ctx context.Context) string {
	s := From(ctx)
	switch {
	case s.Selected != "" && Allows(ctx, s.Selected) && uuid.Validate(s.Selected) == nil:
		return s.Selected
	case !s.All && len(s.IDs) > 0:
		return s.IDs[0]
	}
	return ""
}

// Listed are the branches a list may show; limited is false when it may show
// everything.
func Listed(ctx context.Context) (ids []string, limited bool) {
	s := From(ctx)
	switch {
	case s.Selected != "" && Allows(ctx, s.Selected) && uuid.Validate(s.Selected) == nil:
		return []string{s.Selected}, true
	case s.Selected != "":
		return []string{uuid.Nil.String()[:35] + "1"}, true
	case s.All:
		return nil, false
	case len(s.IDs) == 0:
		return []string{uuid.Nil.String()[:35] + "1"}, true
	}
	return s.IDs, true
}

// OwnedCond is Cond without the choice of a branch: for one document, or for
// what a form may pick.
func OwnedCond(ctx context.Context, col string) string {
	s := From(ctx)
	if s.All {
		return "TRUE"
	}
	return in(col, s.IDs)
}

// in only writes UUIDs into the query, so it needs no parameters.
func in(col string, ids []string) string {
	quoted := make([]string, 0, len(ids))
	for _, id := range ids {
		if u, err := uuid.Parse(id); err == nil {
			quoted = append(quoted, "'"+u.String()+"'")
		}
	}
	if len(quoted) == 0 {
		return "FALSE"
	}
	return col + " IN (" + strings.Join(quoted, ",") + ")"
}

// Where limits a list; a query nobody limits is left as it is.
func Where(ctx context.Context, q *gorm.DB, col string) *gorm.DB { return where(q, Cond(ctx, col)) }

// Owned limits the read of one document.
func Owned(ctx context.Context, q *gorm.DB, col string) *gorm.DB {
	return where(q, OwnedCond(ctx, col))
}

func where(q *gorm.DB, cond string) *gorm.DB {
	if cond == "TRUE" {
		return q
	}
	return q.Where(cond)
}
