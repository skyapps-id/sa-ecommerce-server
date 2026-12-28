package product

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/locale"
)

func (u *Usecase) Create(ctx context.Context, in entity.Product) (*entity.Product, error) {
	in.ID = ""
	for i := range in.Variants {
		in.Variants[i].ID = ""
	}
	return u.save(ctx, &in, true)
}

func (u *Usecase) Update(ctx context.Context, in entity.Product) (*entity.Product, error) {
	if !validID(in.ID) {
		return nil, errNotFound()
	}
	return u.save(ctx, &in, false)
}

func (u *Usecase) save(ctx context.Context, in *entity.Product, create bool) (*entity.Product, error) {
	if err := normalize(in); err != nil {
		return nil, err
	}

	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		var existing []entity.ProductVariant
		if !create {
			current, err := u.products.FindByID(ctx, in.ID, tx)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errNotFound()
			}
			if err != nil {
				return internal(ctx, "failed to read product", err)
			}
			existing = current.Variants
		}

		if _, err := u.categories.FindByID(ctx, in.CategoryID, tx); errors.Is(err, gorm.ErrRecordNotFound) {
			return invalid("category_id", "not found")
		} else if err != nil {
			return internal(ctx, "failed to read category", err)
		}
		if err := u.checkSlugs(ctx, tx, in); err != nil {
			return err
		}
		if err := u.checkSKUs(ctx, tx, in, existing); err != nil {
			return err
		}

		if create {
			if err := u.products.Create(ctx, tx, in); err != nil {
				return saveError(ctx, "failed to save product", err)
			}
		} else if err := u.products.Update(ctx, tx, in); err != nil {
			return saveError(ctx, "failed to save product", err)
		}
		if err := u.saveVariants(ctx, tx, in, existing); err != nil {
			return err
		}
		if err := u.products.ReplaceImages(ctx, tx, in.ID, in.Images); err != nil {
			return internal(ctx, "failed to save product images", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, in.ID)
}

// checkSKUs refuses SKUs used by another product. SKUs of this product's own
// variants may move between its variants.
func (u *Usecase) checkSKUs(ctx context.Context, tx *gorm.DB, in *entity.Product, existing []entity.ProductVariant) error {
	skus := make([]string, len(in.Variants))
	for i, v := range in.Variants {
		skus[i] = v.SKU
	}
	own := make([]string, len(existing))
	for i, v := range existing {
		own[i] = v.ID
	}
	taken, err := u.products.SKUsTaken(ctx, tx, skus, own)
	if err != nil {
		return internal(ctx, "failed to check variant sku", err)
	}
	if len(taken) == 0 {
		return nil
	}
	for i, sku := range skus {
		for _, t := range taken {
			if sku == t {
				return errSKUTaken(fmt.Sprintf("variants[%d].sku", i))
			}
		}
	}
	return errSKUTaken("variants")
}

// saveVariants deletes variants left out of the request first, so a new
// variant may reuse the SKU or options of a deleted one.
func (u *Usecase) saveVariants(ctx context.Context, tx *gorm.DB, in *entity.Product, existing []entity.ProductVariant) error {
	keep := map[string]bool{}
	for i, v := range in.Variants {
		if v.ID == "" {
			continue
		}
		found := false
		for _, e := range existing {
			if e.ID == v.ID {
				found = true
				break
			}
		}
		if !found {
			return invalid(fmt.Sprintf("variants[%d].id", i), "not a variant of this product")
		}
		keep[v.ID] = true
	}

	var removed []string
	for _, e := range existing {
		if !keep[e.ID] {
			removed = append(removed, e.ID)
		}
	}
	if err := u.products.DeleteVariants(ctx, tx, removed); err != nil {
		if isForeignKeyViolation(err) {
			return apperror.New(apperror.VariantInUse, "variant is in use; deactivate it instead")
		}
		return internal(ctx, "failed to delete variants", err)
	}

	for i := range in.Variants {
		v := &in.Variants[i]
		v.ProductID = in.ID
		if v.ID != "" {
			if err := u.products.UpdateVariant(ctx, tx, v); err != nil {
				return saveError(ctx, "failed to save variant", err)
			}
			continue
		}
		v.StockOnHand = v.InitialStock
		if err := u.products.CreateVariant(ctx, tx, v); err != nil {
			return saveError(ctx, "failed to save variant", err)
		}
		if v.InitialStock > 0 {
			if err := u.stock.Record(ctx, tx, &entity.StockMovement{
				VariantID:   v.ID,
				DeltaOnHand: v.InitialStock,
				Reason:      entity.StockReasonInitial,
			}); err != nil {
				return internal(ctx, "failed to record stock", err)
			}
		}
	}
	return nil
}

// checkSlugs refuses a slug, in any language, that another product uses in
// any language (RFC 0005 L6).
func (u *Usecase) checkSlugs(ctx context.Context, tx *gorm.DB, in *entity.Product) error {
	check := func(field, s string) error {
		taken, err := u.products.SlugTaken(ctx, tx, s, in.ID)
		if err != nil {
			return internal(ctx, "failed to check product slug", err)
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
