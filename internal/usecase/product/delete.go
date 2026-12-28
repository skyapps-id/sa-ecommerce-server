package product

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/pkg/apperror"
)

// Delete removes a product with its variants and images. Products that were
// ordered are refused by foreign keys; archive those instead.
func (u *Usecase) Delete(ctx context.Context, id string) error {
	if !validID(id) {
		return errNotFound()
	}
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.products.FindByID(ctx, id, tx); errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound()
		} else if err != nil {
			return internal(ctx, "failed to read product", err)
		}
		if err := u.products.Delete(ctx, tx, id); err != nil {
			if isForeignKeyViolation(err) {
				return apperror.New(apperror.ProductInUse, "product is in use; archive it instead")
			}
			return internal(ctx, "failed to delete product", err)
		}
		return nil
	})
}
