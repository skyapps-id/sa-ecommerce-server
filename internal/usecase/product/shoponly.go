package product

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// maxBulk is one page of the product list at its longest.
const maxBulk = 100

func (u *Usecase) SetShopOnly(ctx context.Context, ids []string, shopOnly bool) ([]string, error) {
	if len(ids) == 0 || len(ids) > maxBulk {
		return nil, invalid("ids", fmt.Sprintf("1 to %d products", maxBulk))
	}
	for _, id := range ids {
		if !validID(id) {
			return nil, invalid("ids", "must be uuids")
		}
	}
	var skipped []string
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) (err error) {
		skipped, err = u.products.SetShopOnly(ctx, tx, ids, shopOnly)
		return err
	})
	if err != nil {
		return nil, internal(ctx, "failed to change where products are sold", err)
	}
	return skipped, nil
}
