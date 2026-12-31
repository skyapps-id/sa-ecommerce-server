package product

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/locale"
)

func (u *Usecase) Create(ctx context.Context, actor string, in entity.Product) (*entity.Product, error) {
	in.ID = ""
	for i := range in.Variants {
		in.Variants[i].ID = ""
	}
	return u.save(ctx, actor, &in, true)
}

func (u *Usecase) Update(ctx context.Context, actor string, in entity.Product) (*entity.Product, error) {
	if !validID(in.ID) {
		return nil, errNotFound()
	}
	return u.save(ctx, actor, &in, false)
}

func (u *Usecase) save(ctx context.Context, actor string, in *entity.Product, create bool) (*entity.Product, error) {
	if err := normalize(in); err != nil {
		return nil, err
	}

	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		opening, err := u.saveTx(ctx, tx, in, create)
		if err != nil {
			return err
		}
		return u.opening.PostOpening(ctx, tx, actor, opening)
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, in.ID)
}

// saveTx writes a normalized product in the caller's transaction and returns
// the opening stock still to post.
func (u *Usecase) saveTx(ctx context.Context, tx *gorm.DB, in *entity.Product, create bool) ([]entity.StockLineInput, error) {
	var existing []entity.ProductVariant
	if !create {
		current, err := u.products.FindByID(ctx, in.ID, tx)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errNotFound()
		}
		if err != nil {
			return nil, internal(ctx, "failed to read product", err)
		}
		existing = current.Variants
		keepUnits(in, existing)
		if err := checkLocked(in, current); err != nil {
			return nil, err
		}
	}

	if _, err := u.categories.FindByID(ctx, in.CategoryID, tx); errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, invalid("category_id", "not found")
	} else if err != nil {
		return nil, internal(ctx, "failed to read category", err)
	}
	if err := u.checkSlugs(ctx, tx, in); err != nil {
		return nil, err
	}
	if err := u.checkSKUs(ctx, tx, in, existing); err != nil {
		return nil, err
	}
	if err := u.checkBarcodes(ctx, tx, in, existing); err != nil {
		return nil, err
	}

	if create {
		if err := u.products.Create(ctx, tx, in); err != nil {
			return nil, saveError(ctx, "failed to save product", err)
		}
	} else if err := u.products.Update(ctx, tx, in); err != nil {
		return nil, saveError(ctx, "failed to save product", err)
	}
	opening, err := u.saveVariants(ctx, tx, in, existing)
	if err != nil {
		return nil, err
	}
	if err := u.products.ReplaceImages(ctx, tx, in.ID, in.Images); err != nil {
		return nil, internal(ctx, "failed to save product images", err)
	}
	return opening, nil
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

// checkBarcodes refuses barcodes used by another product, like checkSKUs.
func (u *Usecase) checkBarcodes(ctx context.Context, tx *gorm.DB, in *entity.Product, existing []entity.ProductVariant) error {
	var codes []string
	for _, v := range in.Variants {
		if v.Barcode != "" {
			codes = append(codes, v.Barcode)
		}
	}
	own := make([]string, len(existing))
	for i, v := range existing {
		own[i] = v.ID
	}
	taken, err := u.products.BarcodesTaken(ctx, tx, codes, own)
	if err != nil {
		return internal(ctx, "failed to check variant barcode", err)
	}
	for i, v := range in.Variants {
		if v.Barcode != "" && slices.Contains(taken, v.Barcode) {
			return errBarcodeTaken(fmt.Sprintf("variants[%d].barcode", i))
		}
	}
	return nil
}

// saveVariants deletes variants left out of the request first, so a new
// variant may reuse the SKU or options of a deleted one.
func (u *Usecase) saveVariants(ctx context.Context, tx *gorm.DB, in *entity.Product, existing []entity.ProductVariant) ([]entity.StockLineInput, error) {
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
			return nil, invalid(fmt.Sprintf("variants[%d].id", i), "not a variant of this product")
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
			return nil, apperror.New(apperror.VariantInUse, "variant is in use; deactivate it instead")
		}
		return nil, internal(ctx, "failed to delete variants", err)
	}

	var opening []entity.StockLineInput

	for i := range in.Variants {
		v := &in.Variants[i]
		v.ProductID = in.ID
		if v.ID != "" {
			if err := u.products.UpdateVariant(ctx, tx, v); err != nil {
				return nil, variantError(ctx, i, err)
			}
		} else {
			if err := u.products.CreateVariant(ctx, tx, v); err != nil {
				return nil, variantError(ctx, i, err)
			}
			if v.InitialStock > 0 {
				opening = append(opening, entity.StockLineInput{VariantID: v.ID,
					Qty: decimal.NewFromInt(int64(v.InitialStock)), UnitCost: v.InitialCost})
			}
		}
		if err := u.products.ReplaceVariantUnits(ctx, tx, v.ID, v.Units); err != nil {
			return nil, variantError(ctx, i, err)
		}
	}
	return opening, nil
}

// variantError reports a unit that does not exist on the variant's field.
func variantError(ctx context.Context, i int, err error) error {
	if isForeignKeyViolation(err) {
		return invalid(fmt.Sprintf("variants[%d].unit_id", i), "unknown unit")
	}
	return saveError(ctx, "failed to save variant", err)
}

// keepUnits leaves a variant's base unit as it is when the request names none.
func keepUnits(in *entity.Product, existing []entity.ProductVariant) {
	for i := range in.Variants {
		v := &in.Variants[i]
		if v.UnitID != "" {
			continue
		}
		for _, e := range existing {
			if e.ID == v.ID {
				v.UnitID = e.UnitID
			}
		}
	}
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
