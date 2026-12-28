package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/locale"
)

// JSONStrings stores a []string in a jsonb column; nil is written as [].
type JSONStrings []string

func (s JSONStrings) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]string(s))
	return string(b), err
}

func (s *JSONStrings) Scan(src any) error {
	return scanJSON(src, s)
}

// JSONStringMap stores a map[string]string in a jsonb column; nil is written as {}.
type JSONStringMap map[string]string

func (m JSONStringMap) Value() (driver.Value, error) {
	if m == nil {
		return "{}", nil
	}
	b, err := json.Marshal(map[string]string(m))
	return string(b), err
}

func (m *JSONStringMap) Scan(src any) error {
	return scanJSON(src, m)
}

func scanJSON(src, dst any) error {
	switch v := src.(type) {
	case nil:
		return nil
	case []byte:
		return json.Unmarshal(v, dst)
	case string:
		return json.Unmarshal([]byte(v), dst)
	default:
		return fmt.Errorf("unsupported json source %T", src)
	}
}

// JSONObject stores a map[string]T in a jsonb column; nil is written as {}.
// Translations use it: {"en": {...}}.
type JSONObject[T any] map[string]T

func (m JSONObject[T]) Value() (driver.Value, error) {
	if m == nil {
		return "{}", nil
	}
	b, err := json.Marshal(map[string]T(m))
	return string(b), err
}

func (m *JSONObject[T]) Scan(src any) error {
	return scanJSON(src, m)
}

// CategoryTranslations and ProductTranslations are the translations columns.
type (
	CategoryTranslations = JSONObject[entity.CategoryTranslation]
	ProductTranslations  = JSONObject[entity.ProductTranslation]
)

// AnySlug matches slug in the slug column or in any translation, since slugs
// share one namespace across languages (RFC 0005 L6). prefix is a table alias
// with its dot, or "".
func AnySlug(prefix, slug string) (string, []any) {
	cond := prefix + "slug = ?"
	args := []any{slug}
	for _, loc := range locale.Translated {
		cond += " OR " + prefix + "translations->'" + loc + "'->>'slug' = ?"
		args = append(args, slug)
	}
	return "(" + cond + ")", args
}

// AnyName is AnySlug for an ILIKE pattern on name.
func AnyName(prefix, pattern string) (string, []any) {
	cond := prefix + "name ILIKE ?"
	args := []any{pattern}
	for _, loc := range locale.Translated {
		cond += " OR " + prefix + "translations->'" + loc + "'->>'name' ILIKE ?"
		args = append(args, pattern)
	}
	return "(" + cond + ")", args
}
