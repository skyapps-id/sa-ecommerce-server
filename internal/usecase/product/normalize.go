package product

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/barcode"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/slug"
)

const (
	maxNameLen        = 150
	maxSlugLen        = 160
	maxDescriptionLen = 5000
	maxOptions        = 3
	maxOptionNameLen  = 30
	maxOptionValueLen = 50
	maxVariants       = 100
	maxSKULen         = 64
	maxWeightGram     = 1_000_000 // 1 ton
	maxStock          = 1_000_000
	maxImages         = 10
	maxURLLen         = 1000
	maxAltLen         = 150
)

var skuPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// normalize trims and checks a product before it is saved; it touches no
// storage, so every rule here is unit-tested directly.
func normalize(p *entity.Product) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > maxNameLen {
		return invalid("name", fmt.Sprintf("required, at most %d characters", maxNameLen))
	}
	source := p.Slug
	if strings.TrimSpace(source) == "" {
		source = p.Name
	}
	p.Slug = slug.Make(source)
	if p.Slug == "" || len(p.Slug) > maxSlugLen {
		return invalid("slug", fmt.Sprintf("needs letters or digits, at most %d characters", maxSlugLen))
	}
	p.Description = strings.TrimSpace(p.Description)
	if utf8.RuneCountInString(p.Description) > maxDescriptionLen {
		return invalid("description", fmt.Sprintf("at most %d characters", maxDescriptionLen))
	}
	if p.Status == "" {
		p.Status = entity.ProductDraft
	}
	if !p.Status.Valid() {
		return invalid("status", "must be draft, active or archived")
	}
	if !validID(p.CategoryID) {
		return invalid("category_id", "must be a uuid")
	}
	if err := normalizeOptionNames(p); err != nil {
		return err
	}
	if err := normalizeTranslations(p); err != nil {
		return err
	}
	if err := normalizeVariants(p); err != nil {
		return err
	}
	if err := normalizeStock(p); err != nil {
		return err
	}
	specs, field, reason := entity.NormalizeSpecs(p.Specs, true)
	if field != "" {
		return invalid(field, reason)
	}
	p.Specs = specs
	links, field, reason := entity.NormalizeShopLinks(p.ShopLinks)
	if field != "" {
		return invalid(field, reason)
	}
	p.ShopLinks = links
	if p.ShopOnly && len(links) == 0 {
		return invalid("shop_links."+entity.Shops[0], "required while the product is sold only there")
	}
	return normalizeImages(p)
}

func normalizeOptionNames(p *entity.Product) error {
	if len(p.OptionNames) > maxOptions {
		return invalid("option_names", fmt.Sprintf("at most %d options", maxOptions))
	}
	seen := map[string]bool{}
	for i, name := range p.OptionNames {
		name = strings.TrimSpace(name)
		field := fmt.Sprintf("option_names[%d]", i)
		if name == "" || utf8.RuneCountInString(name) > maxOptionNameLen {
			return invalid(field, fmt.Sprintf("required, at most %d characters", maxOptionNameLen))
		}
		key := strings.ToLower(name)
		if seen[key] {
			return invalid(field, "duplicate option")
		}
		seen[key] = true
		p.OptionNames[i] = name
	}
	if p.OptionNames == nil {
		p.OptionNames = []string{}
	}
	return nil
}

func normalizeVariants(p *entity.Product) error {
	if len(p.Variants) == 0 {
		return invalid("variants", "at least one variant")
	}
	if len(p.Variants) > maxVariants {
		return invalid("variants", fmt.Sprintf("at most %d variants", maxVariants))
	}
	if len(p.OptionNames) == 0 && len(p.Variants) > 1 {
		return invalid("variants", "a product without options has exactly one variant")
	}

	skus := map[string]bool{}
	barcodes := map[string]bool{}
	combos := map[string]bool{}
	ids := map[string]bool{}
	anyActive := false
	for i := range p.Variants {
		v := &p.Variants[i]
		field := func(name string) string { return fmt.Sprintf("variants[%d].%s", i, name) }

		if v.ID != "" {
			if !validID(v.ID) || ids[v.ID] {
				return invalid(field("id"), "must be a unique uuid")
			}
			ids[v.ID] = true
		}
		v.SKU = strings.TrimSpace(v.SKU)
		if v.SKU == "" || len(v.SKU) > maxSKULen || !skuPattern.MatchString(v.SKU) {
			return invalid(field("sku"), fmt.Sprintf("letters, digits, . _ - only, at most %d characters", maxSKULen))
		}
		if skus[strings.ToUpper(v.SKU)] {
			return invalid(field("sku"), "duplicate sku")
		}
		skus[strings.ToUpper(v.SKU)] = true

		v.Barcode = strings.TrimSpace(v.Barcode)
		if v.Barcode != "" {
			if !barcode.Is(v.Barcode) {
				return invalid(field("barcode"), "must be 8, 12, 13 or 14 digits")
			}
			if barcodes[v.Barcode] {
				return errBarcodeTaken(field("barcode"))
			}
			barcodes[v.Barcode] = true
		}

		combo, err := normalizeVariantOptions(v, p.OptionNames, field("options"))
		if err != nil {
			return err
		}
		if combos[combo] {
			return invalid(field("options"), "two variants have the same options")
		}
		combos[combo] = true

		if msg := priceProblem(v.Price); msg != "" {
			return invalid(field("price"), msg)
		}
		if c := v.CompareAtPrice; c != nil {
			if msg := priceProblem(*c); msg != "" {
				return invalid(field("compare_at_price"), msg)
			}
			if !c.GreaterThan(v.Price) {
				return invalid(field("compare_at_price"), "must be greater than price")
			}
		}
		if v.WeightGram < 1 || v.WeightGram > maxWeightGram {
			return invalid(field("weight_gram"), "must be between 1 and 1000000")
		}
		if v.InitialStock < 0 || v.InitialStock > maxStock {
			return invalid(field("initial_stock"), "must be between 0 and 1000000")
		}
		v.SortOrder = i
		anyActive = anyActive || v.IsActive
	}
	if p.Status == entity.ProductActive && !anyActive {
		return invalid("status", "an active product needs an active variant")
	}
	return nil
}

// normalizeVariantOptions requires exactly the product's option names and
// returns a key that is equal for equal option sets.
func normalizeVariantOptions(v *entity.ProductVariant, names []string, field string) (string, error) {
	if len(v.Options) != len(names) {
		return "", invalid(field, "must set exactly the product's options")
	}
	out := make(map[string]string, len(names))
	parts := make([]string, 0, len(names))
	for _, name := range names {
		value, ok := v.Options[name]
		value = strings.TrimSpace(value)
		if !ok || value == "" || utf8.RuneCountInString(value) > maxOptionValueLen {
			return "", invalid(field, fmt.Sprintf("%q needs a value of at most %d characters", name, maxOptionValueLen))
		}
		out[name] = value
		parts = append(parts, name+"\x00"+strings.ToLower(value))
	}
	sort.Strings(parts)
	v.Options = out
	return strings.Join(parts, "\x01"), nil
}

func normalizeImages(p *entity.Product) error {
	if len(p.Images) > maxImages {
		return invalid("images", fmt.Sprintf("at most %d images", maxImages))
	}
	for i := range p.Images {
		img := &p.Images[i]
		img.URL = strings.TrimSpace(img.URL)
		img.Alt = strings.TrimSpace(img.Alt)
		if len(img.URL) > maxURLLen ||
			!(strings.HasPrefix(img.URL, "https://") || strings.HasPrefix(img.URL, "http://")) {
			return invalid(fmt.Sprintf("images[%d].url", i), "must be an http(s) url")
		}
		if utf8.RuneCountInString(img.Alt) > maxAltLen {
			return invalid(fmt.Sprintf("images[%d].alt", i), fmt.Sprintf("at most %d characters", maxAltLen))
		}
		img.SortOrder = i
	}
	return nil
}

// maxPrice is Rp1 triliun; numeric(18,2) holds far more.
var maxPrice = decimal.New(1, 12)

// priceProblem returns why a rupiah amount is not a valid price, or "".
func priceProblem(d decimal.Decimal) string {
	switch {
	case !money.Valid(d):
		return fmt.Sprintf("at most %d decimal places", money.Decimals)
	case !d.IsPositive() || d.GreaterThan(maxPrice):
		return "must be between 1 and 1000000000000"
	}
	return ""
}

// normalizeTranslations trims each translation and drops empty ones. Errors
// are keyed like translations.en.name (RFC 0005).
func normalizeTranslations(p *entity.Product) error {
	locs := make([]string, 0, len(p.Translations))
	for loc := range p.Translations {
		locs = append(locs, loc)
	}
	sort.Strings(locs)

	out := make(map[string]entity.ProductTranslation, len(locs))
	for _, loc := range locs {
		t := p.Translations[loc]
		prefix := "translations." + loc + "."
		if !locale.IsTranslated(loc) {
			return invalid("translations."+loc, "unsupported language")
		}
		t.Name = strings.TrimSpace(t.Name)
		t.Description = strings.TrimSpace(t.Description)
		anyOption := false
		for i := range t.OptionNames {
			t.OptionNames[i] = strings.TrimSpace(t.OptionNames[i])
			anyOption = anyOption || t.OptionNames[i] != ""
		}
		if t.Name == "" && strings.TrimSpace(t.Slug) == "" && t.Description == "" && !anyOption {
			continue
		}

		if t.Name == "" || utf8.RuneCountInString(t.Name) > maxNameLen {
			return invalid(prefix+"name", fmt.Sprintf("required, at most %d characters", maxNameLen))
		}
		source := t.Slug
		if strings.TrimSpace(source) == "" {
			source = t.Name
		}
		t.Slug = slug.Make(source)
		if t.Slug == "" || len(t.Slug) > maxSlugLen {
			return invalid(prefix+"slug", fmt.Sprintf("needs letters or digits, at most %d characters", maxSlugLen))
		}
		if utf8.RuneCountInString(t.Description) > maxDescriptionLen {
			return invalid(prefix+"description", fmt.Sprintf("at most %d characters", maxDescriptionLen))
		}

		if !anyOption {
			t.OptionNames = nil
		} else {
			if len(t.OptionNames) != len(p.OptionNames) {
				return invalid(prefix+"option_names", "one name per product option")
			}
			seen := map[string]bool{}
			for i, name := range t.OptionNames {
				field := fmt.Sprintf("%soption_names[%d]", prefix, i)
				if name == "" || utf8.RuneCountInString(name) > maxOptionNameLen {
					return invalid(field, fmt.Sprintf("required, at most %d characters", maxOptionNameLen))
				}
				if seen[strings.ToLower(name)] {
					return invalid(field, "duplicate option")
				}
				seen[strings.ToLower(name)] = true
			}
		}
		out[loc] = t
	}
	p.Translations = out
	return nil
}
