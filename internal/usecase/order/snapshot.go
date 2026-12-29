package order

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
)

// OrderedItem opens like the order itself: only for its shopper.
func (u *Usecase) OrderedItem(ctx context.Context, orderNo string, access usecase.OrderAccess, variantID string) (*usecase.OrderedItem, error) {
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	var item *entity.OrderItem
	for i := range o.Items {
		if o.Items[i].VariantID == variantID {
			item = &o.Items[i]
		}
	}
	if item == nil {
		return nil, errOrderNotFound()
	}
	out := &usecase.OrderedItem{Order: o, Item: *item}
	out.Snapshot, err = u.Orders.ItemSnapshot(ctx, item.ID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, internal(ctx, "failed to read product snapshot", err)
	}
	out.Live, err = u.Catalog.GetPublic(ctx, item.ProductID)
	var appErr *apperror.AppError
	if err != nil && !(errors.As(err, &appErr) && appErr.BizCode == apperror.ProductNotFound) {
		return nil, err
	}
	return out, nil
}
