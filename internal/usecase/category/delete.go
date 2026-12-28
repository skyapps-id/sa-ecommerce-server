package category

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/pkg/apperror"
)

func (u *Usecase) Delete(ctx context.Context, id string) error {
	if !validID(id) {
		return errNotFound()
	}
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.categories.FindByID(ctx, id, tx); errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound()
		} else if err != nil {
			return internal(ctx, "failed to read category", err)
		}
		if has, err := u.categories.HasChildren(ctx, tx, id); err != nil {
			return internal(ctx, "failed to check sub-categories", err)
		} else if has {
			return apperror.New(apperror.CategoryInUse, "category has sub-categories")
		}
		if err := u.categories.Delete(ctx, tx, id); err != nil {
			if isForeignKeyViolation(err) {
				return apperror.New(apperror.CategoryInUse, "category is in use")
			}
			return internal(ctx, "failed to delete category", err)
		}
		return nil
	})
}
