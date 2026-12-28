package category

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/slug"
)

// maxDepth bounds the parent walk; deeper trees are refused as well.
const maxDepth = 5

func (u *Usecase) save(ctx context.Context, in *entity.Category, create bool) (*entity.Category, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		return nil, invalid("name", "required, at most 100 characters")
	}
	// An empty slug follows the name.
	source := in.Slug
	if strings.TrimSpace(source) == "" {
		source = in.Name
	}
	in.Slug = slug.Make(source)
	if in.Slug == "" || len(in.Slug) > 120 {
		return nil, invalid("slug", "needs letters or digits, at most 120 characters")
	}
	if in.ParentID != nil && !validID(*in.ParentID) {
		return nil, invalid("parent_id", "must be a uuid")
	}

	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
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
		if taken, err := u.categories.SlugTaken(ctx, tx, in.Slug, in.ID); err != nil {
			return internal(ctx, "failed to check category slug", err)
		} else if taken {
			return errSlugTaken()
		}

		var err error
		if create {
			err = u.categories.Create(ctx, tx, in)
		} else {
			err = u.categories.Update(ctx, tx, in)
		}
		if isUniqueViolation(err) {
			return errSlugTaken()
		}
		if err != nil {
			return internal(ctx, "failed to save category", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, in.ID)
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

func errSlugTaken() error {
	return apperror.New(apperror.CategorySlugTaken, "category slug already used").
		WithDetails(map[string]string{"slug": "taken"})
}
