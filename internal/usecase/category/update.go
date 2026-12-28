package category

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

func (u *Usecase) Update(ctx context.Context, in entity.Category) (*entity.Category, error) {
	if !validID(in.ID) {
		return nil, errNotFound()
	}
	return u.save(ctx, &in, false)
}
