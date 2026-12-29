package product

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
)

const maxNoteLen = 200

// AdjustStock adds delta (negative to reduce) to a variant's stock on hand and
// records it in the ledger. Stock never drops below what orders reserved.
func (u *Usecase) AdjustStock(ctx context.Context, variantID string, delta int, note string) (*entity.ProductVariant, error) {
	if !validID(variantID) {
		return nil, errVariantNotFound()
	}
	if delta == 0 || delta > maxStock || delta < -maxStock {
		return nil, invalid("delta", "must be non-zero, between -1000000 and 1000000")
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > maxNoteLen {
		return nil, invalid("note", "at most 200 characters")
	}

	var out *entity.ProductVariant
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.stock.FindVariant(ctx, tx, variantID); errors.Is(err, gorm.ErrRecordNotFound) {
			return errVariantNotFound()
		} else if err != nil {
			return internal(ctx, "failed to read variant", err)
		}
		ok, err := u.stock.AdjustOnHand(ctx, tx, variantID, delta)
		if err != nil {
			return internal(ctx, "failed to adjust stock", err)
		}
		if !ok {
			return apperror.New(apperror.StockBelowReserved, "stock cannot go below reserved stock").
				WithDetails(map[string]string{"delta": "too low"})
		}
		if err := u.stock.Record(ctx, tx, &entity.StockMovement{
			VariantID:   variantID,
			DeltaOnHand: delta,
			Reason:      entity.StockReasonAdjustment,
			Note:        note,
		}); err != nil {
			return internal(ctx, "failed to record stock", err)
		}
		out, err = u.stock.FindVariant(ctx, tx, variantID)
		if err != nil {
			return internal(ctx, "failed to read variant", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

const maxMovementsLimit = 100

// StockMovements pages a variant's stock ledger, newest first, each row with
// the stock right after it.
func (u *Usecase) StockMovements(ctx context.Context, variantID string, page, limit int) (*entity.StockMovementList, error) {
	if !validID(variantID) {
		return nil, errVariantNotFound()
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > maxMovementsLimit {
		limit = 20
	}
	out := &entity.StockMovementList{}
	// One transaction, so the rows count back from the stock read with them.
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		v, err := u.stock.FindVariant(ctx, tx, variantID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errVariantNotFound()
		} else if err != nil {
			return internal(ctx, "failed to read variant", err)
		}
		out.Variant = *v
		out.Items, out.HasMore, err = u.stock.Movements(ctx, tx, variantID, page, limit)
		if err != nil {
			return internal(ctx, "failed to list stock movements", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
