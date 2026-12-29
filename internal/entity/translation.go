package entity

import "sa-ecommerce/server/internal/pkg/locale"

// Translations hold content in languages other than locale.Default (RFC 0005).
// An empty field falls back to the default-language content.

type CategoryTranslation struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type ProductTranslation struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	// OptionNames translate the product's OptionNames by position.
	OptionNames []string `json:"option_names,omitempty"`
}

func pick(translated, fallback string) string {
	if translated != "" {
		return translated
	}
	return fallback
}

// slugsOf maps every language to its slug, falling back to the default one.
func slugsOf(base string, translated func(loc string) string) map[string]string {
	out := map[string]string{locale.Default: base}
	for _, loc := range locale.Translated {
		out[loc] = pick(translated(loc), base)
	}
	return out
}

// Slugs maps every language to the category's slug in it.
func (c Category) Slugs() map[string]string {
	return slugsOf(c.Slug, func(loc string) string { return c.Translations[loc].Slug })
}

// Localized returns the category with name and slug in loc.
func (c Category) Localized(loc string) Category {
	if t, ok := c.Translations[loc]; ok {
		c.Name = pick(t.Name, c.Name)
		c.Slug = pick(t.Slug, c.Slug)
	}
	return c
}

func (c CategoryRef) Slugs() map[string]string {
	return slugsOf(c.Slug, func(loc string) string { return c.Translations[loc].Slug })
}

func (c CategoryRef) Localized(loc string) CategoryRef {
	if t, ok := c.Translations[loc]; ok {
		c.Name = pick(t.Name, c.Name)
		c.Slug = pick(t.Slug, c.Slug)
	}
	return c
}

// Slugs maps every language to the product's slug in it.
func (p Product) Slugs() map[string]string {
	return slugsOf(p.Slug, func(loc string) string { return p.Translations[loc].Slug })
}

// Localized returns a copy of the product in loc: name, slug, description,
// category, specifications and option names. Variant options are re-keyed by the translated
// option names so option_names and options keep matching.
func (p Product) Localized(loc string) Product {
	if p.Category != nil {
		c := p.Category.Localized(loc)
		p.Category = &c
	}
	p.Specs = localizedSpecs(p.Specs, loc)
	t, ok := p.Translations[loc]
	if !ok {
		return p
	}
	p.Name = pick(t.Name, p.Name)
	p.Slug = pick(t.Slug, p.Slug)
	p.Description = pick(t.Description, p.Description)
	if len(t.OptionNames) != len(p.OptionNames) || len(p.OptionNames) == 0 {
		return p
	}
	rename := make(map[string]string, len(p.OptionNames))
	names := make([]string, len(p.OptionNames))
	for i, name := range p.OptionNames {
		names[i] = pick(t.OptionNames[i], name)
		rename[name] = names[i]
	}
	p.OptionNames = names
	variants := make([]ProductVariant, len(p.Variants))
	for i, v := range p.Variants {
		opts := make(map[string]string, len(v.Options))
		for k, val := range v.Options {
			opts[pick(rename[k], k)] = val
		}
		v.Options = opts
		variants[i] = v
	}
	p.Variants = variants
	return p
}

func (s ProductSummary) Slugs() map[string]string {
	return slugsOf(s.Slug, func(loc string) string { return s.Translations[loc].Slug })
}

func (s ProductSummary) Localized(loc string) ProductSummary {
	s.Category = s.Category.Localized(loc)
	if t, ok := s.Translations[loc]; ok {
		s.Name = pick(t.Name, s.Name)
		s.Slug = pick(t.Slug, s.Slug)
	}
	return s
}
