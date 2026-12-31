package category

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/slug"
)

// maxDepth bounds the parent walk; deeper trees are refused as well.
const maxDepth = 5

func (u *Usecase) save(ctx context.Context, in *entity.Category, create bool) (*entity.Category, error) {
	if err := normalize(in); err != nil {
		return nil, err
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error { return u.saveTx(ctx, tx, in, create) })
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, in.ID)
}

// normalize trims and checks what needs no storage.
func normalize(in *entity.Category) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		return invalid("name", "required, at most 100 characters")
	}
	// An empty slug follows the name.
	source := in.Slug
	if strings.TrimSpace(source) == "" {
		source = in.Name
	}
	in.Slug = slug.Make(source)
	if in.Slug == "" || len(in.Slug) > 120 {
		return invalid("slug", "needs letters or digits, at most 120 characters")
	}
	if in.ParentID != nil && !validID(*in.ParentID) {
		return invalid("parent_id", "must be a uuid")
	}
	if err := normalizeTranslations(in); err != nil {
		return err
	}
	specs, field, reason := entity.NormalizeSpecs(in.Specs, false)
	if field != "" {
		return invalid(field, reason)
	}
	in.Specs = specs
	return nil
}

// saveTx writes a normalized category in the caller's transaction.
func (u *Usecase) saveTx(ctx context.Context, tx *gorm.DB, in *entity.Category, create bool) error {
	if !create {
		if _, err := u.categories.FindByID(ctx, in.ID, tx); errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound()
		} else if err != nil {
			return internal(ctx, "failed to read category", err)
		}
	}
	if err := u.checkParent(ctx, tx, in); err != nil {
		return err
	}
	if err := u.checkSlugs(ctx, tx, in); err != nil {
		return err
	}

	var err error
	if create {
		err = u.categories.Create(ctx, tx, in)
	} else {
		err = u.categories.Update(ctx, tx, in)
	}
	switch uniqueViolation(err) {
	case "uq_categories_slug":
		return errSlugTaken("slug")
	case "uq_categories_slug_en":
		return errSlugTaken("translations.en.slug")
	}
	if err != nil {
		return internal(ctx, "failed to save category", err)
	}
	return nil
}

// checkParent refuses a missing parent, a parent inside the category's own
// subtree (a cycle) and trees deeper than maxDepth.
func (u *Usecase) checkParent(ctx context.Context, tx *gorm.DB, in *entity.Category) error {
	if in.ParentID == nil {
		return nil
	}
	next := *in.ParentID
	for depth := 1; ; depth++ {
		if next == in.ID {
			return invalid("parent_id", "cannot be the category itself or one of its children")
		}
		if depth >= maxDepth {
			return invalid("parent_id", "categories nest at most 5 levels")
		}
		parent, err := u.categories.FindByID(ctx, next, tx)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalid("parent_id", "not found")
		}
		if err != nil {
			return internal(ctx, "failed to read parent category", err)
		}
		if parent.ParentID == nil {
			return nil
		}
		next = *parent.ParentID
	}
}

// errSlugTaken names the field: slug or translations.en.slug.
func errSlugTaken(field string) error {
	return apperror.New(apperror.CategorySlugTaken, "category slug already used").
		WithDetails(map[string]string{field: "taken"})
}

// normalizeTranslations trims each translation and drops empty ones (RFC 0005).
func normalizeTranslations(in *entity.Category) error {
	out := make(map[string]entity.CategoryTranslation, len(in.Translations))
	for loc, t := range in.Translations {
		if !locale.IsTranslated(loc) {
			return invalid("translations."+loc, "unsupported language")
		}
		prefix := "translations." + loc + "."
		t.Name = strings.TrimSpace(t.Name)
		if t.Name == "" && strings.TrimSpace(t.Slug) == "" {
			continue
		}
		if t.Name == "" || utf8.RuneCountInString(t.Name) > 100 {
			return invalid(prefix+"name", "required, at most 100 characters")
		}
		source := t.Slug
		if strings.TrimSpace(source) == "" {
			source = t.Name
		}
		t.Slug = slug.Make(source)
		if t.Slug == "" || len(t.Slug) > 120 {
			return invalid(prefix+"slug", "needs letters or digits, at most 120 characters")
		}
		out[loc] = t
	}
	in.Translations = out
	return nil
}

// checkSlugs refuses a slug, in any language, that another category uses in
// any language (RFC 0005 L6).
func (u *Usecase) checkSlugs(ctx context.Context, tx *gorm.DB, in *entity.Category) error {
	check := func(field, s string) error {
		taken, err := u.categories.SlugTaken(ctx, tx, s, in.ID)
		if err != nil {
			return internal(ctx, "failed to check category slug", err)
		}
		if taken {
			return errSlugTaken(field)
		}
		return nil
	}
	if err := check("slug", in.Slug); err != nil {
		return err
	}
	for _, loc := range locale.Translated {
		if t, ok := in.Translations[loc]; ok {
			if err := check("translations."+loc+".slug", t.Slug); err != nil {
				return err
			}
		}
	}
	return nil
}
