package category

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

func (u *Usecase) Create(ctx context.Context, in entity.Category) (*entity.Category, error) {
	in.ID = ""
	return u.save(ctx, &in, true)
}
