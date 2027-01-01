package product

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

func (u *Usecase) Get(ctx context.Context, id string) (*entity.Product, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	p, err := u.products.FindByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read product", err)
	}
	return p, nil
}

func (u *Usecase) GetPublicBySlug(ctx context.Context, slug string) (*entity.Product, error) {
	p, err := u.products.FindBySlug(ctx, slug)
	return public(ctx, p, err)
}

func (u *Usecase) GetPublic(ctx context.Context, id string) (*entity.Product, error) {
	p, err := u.products.FindByID(ctx, id)
	return public(ctx, p, err)
}

// public passes on a product the storefront may show, with its active variants.
func public(ctx context.Context, p *entity.Product, err error) (*entity.Product, error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read product", err)
	}
	if p.Status != entity.ProductActive || p.Category == nil || !p.Category.IsActive {
		return nil, errNotFound()
	}
	active := p.Variants[:0]
	for _, v := range p.Variants {
		if p.ShopOnly {
			// A flash price is the website's own.
			v.Flash = nil
		}
		if v.IsActive {
			active = append(active, v)
		}
	}
	if len(active) == 0 {
		return nil, errNotFound()
	}
	p.Variants = active
	return p, nil
}
