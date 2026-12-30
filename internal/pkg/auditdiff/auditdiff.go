// Package auditdiff turns two JSON documents into the list of fields that
// changed between them, fit to read and to keep (RFC 0021).
package auditdiff

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"sa-ecommerce/server/internal/entity"
)

const (
	maxChanges = 80
	maxText    = 300
	maxDepth   = 6
)

// Hidden stands for a secret: that it was set is logged, not what it is.
const Hidden = "***"

// labels are the fields people know a document by, best first.
var labels = []string{"order_no", "number", "doc_no", "name", "title", "sku", "code", "label", "email", "slug"}

// skipped fields change by themselves or repeat what others say.
var skipped = map[string]bool{"id": true, "created_at": true, "updated_at": true, "last_login_at": true, "last_used_at": true,
	"position": true, "histories": true, "history": true, "timeline": true, "events": true, "status_history": true}

type leaf struct {
	field string
	value any
}

// Changes compares before with after. A new document lists what it was made
// with, a deleted one what it was. sent, the request, adds what the document
// does not tell: a reason, or everything when there is no document.
func Changes(before, after, sent any) []entity.AuditChange {
	old, cur := flatten(before), flatten(after)
	var out []entity.AuditChange
	seen := map[string]bool{}
	index := make(map[string]any, len(cur))
	for _, l := range cur {
		index[l.field] = l.value
	}
	had := make(map[string]bool, len(old))
	for _, l := range old {
		had[l.field] = true
		if v := index[l.field]; !same(l.value, v) {
			out = append(out, entity.AuditChange{Field: l.field, Old: l.value, New: v})
			seen[last(l.field)] = true
		}
	}
	for _, l := range cur {
		if !had[l.field] && !empty(l.value) {
			out = append(out, entity.AuditChange{Field: l.field, New: l.value})
			seen[last(l.field)] = true
		}
	}
	for _, l := range flatten(sent) {
		_, known := index[l.field]
		if !known && !had[l.field] && !seen[last(l.field)] && !empty(l.value) && l.value != "0" {
			out = append(out, entity.AuditChange{Field: l.field, New: l.value})
		}
	}
	// A document that was deleted keeps only what it had.
	if after == nil {
		out = slices.DeleteFunc(out, func(c entity.AuditChange) bool { return c.New == nil && empty(c.Old) })
	}
	if len(out) > maxChanges {
		out = out[:maxChanges]
	}
	return out
}

func last(field string) string { return field[strings.LastIndex(field, ".")+1:] }

// same treats every kind of nothing as equal: null, "", false and [].
func same(a, b any) bool { return a == b || empty(a) && empty(b) }

func empty(v any) bool { return v == nil || v == "" || v == false }

// flatten lists the values of a document by path, in a steady order.
func flatten(v any) []leaf {
	var out []leaf
	walk("", "", v, 0, &out)
	return out
}

func walk(path, key string, v any, depth int, out *[]leaf) {
	if skipped[key] || depth > maxDepth {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(keys(x)) {
			walk(join(path, k), k, x[k], depth+1, out)
		}
	case []any:
		if text, ok := plain(x); ok {
			*out = append(*out, leaf{path, clean(key, text)})
			return
		}
		used := map[string]int{}
		for i, item := range x {
			name := Label(item)
			if name == "" {
				name = fmt.Sprint(i + 1)
			}
			name = strings.ReplaceAll(name, ".", " ")
			if used[name]++; used[name] > 1 {
				name = fmt.Sprintf("%s (%d)", name, used[name])
			}
			walk(join(path, name), "", item, depth+1, out)
		}
	default:
		if s, ok := v.(string); ok && uuid.Validate(s) == nil {
			return // means nothing to a reader; the name is beside it
		}
		*out = append(*out, leaf{path, clean(key, v)})
	}
}

func keys(m map[string]any) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// plain joins a list of simple values; ids are left out.
func plain(list []any) (string, bool) {
	var parts []string
	for _, v := range list {
		switch v.(type) {
		case map[string]any, []any:
			return "", false
		}
		if s := fmt.Sprint(v); uuid.Validate(s) != nil {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", "), true
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func clean(key string, v any) any {
	if v == nil || v == "" {
		return v
	}
	k := strings.ToLower(key)
	for _, secret := range []string{"password", "token", "secret", "api_key"} {
		if strings.Contains(k, secret) || k == "pin" {
			if _, flag := v.(bool); flag {
				return v
			}
			return Hidden
		}
	}
	switch x := v.(type) {
	case json.Number:
		return x.String()
	case string:
		if strings.Contains(k, "account_n") && !strings.Contains(k, "name") {
			return maskNumber(x)
		}
		x = strings.ReplaceAll(x, "\x00", "")
		if utf8.RuneCountInString(x) > maxText {
			return string([]rune(x)[:maxText]) + "…"
		}
		return x
	}
	return v
}

func maskNumber(s string) string {
	if len(s) <= 4 {
		return Hidden
	}
	return Hidden + s[len(s)-4:]
}

// Label is what people call the first document that has a name.
func Label(docs ...any) string {
	for _, d := range docs {
		m, _ := d.(map[string]any)
		for _, k := range labels {
			if s, ok := m[k].(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

// ID is the document's own id.
func ID(d any) string {
	m, _ := d.(map[string]any)
	s, _ := m["id"].(string)
	return s
}
