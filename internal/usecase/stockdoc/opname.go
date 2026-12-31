package stockdoc

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/usecase/stockengine"
	"sa-ecommerce/server/internal/utils"
)

func (u *Usecase) ListOpnames(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error) {
	if err := paging(&f); err != nil {
		return nil, err
	}
	out, err := u.docs.ListOpnames(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list stock counts", err)
	}
	return out, nil
}

func (u *Usecase) GetOpname(ctx context.Context, id string) (*entity.StockOpname, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	o, err := u.docs.GetOpname(ctx, nil, id, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read stock count", err)
	}
	return o, nil
}

func (u *Usecase) CreateOpname(ctx context.Context, actor string, in entity.OpnameInput) (*entity.StockOpname, error) {
	o, err := newOpname(actor, in)
	if err != nil {
		return nil, err
	}
	if err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error { return u.createOpname(ctx, tx, o) }); err != nil {
		return nil, err
	}
	return u.GetOpname(ctx, o.ID)
}

func newOpname(actor string, in entity.OpnameInput) (*entity.StockOpname, error) {
	switch in.Scope {
	case entity.ScopeAll, entity.ScopeItems:
		in.CategoryID = nil
	case entity.ScopeCategory:
		if in.CategoryID == nil || !validID(*in.CategoryID) {
			return nil, invalid("category_id", "required for a category count")
		}
	default:
		return nil, invalid("scope", "all, category or items")
	}
	n, err := notes(in.Notes)
	if err != nil {
		return nil, err
	}
	day, err := businessDate(in.BusinessDate)
	if err != nil {
		return nil, err
	}
	return &entity.StockOpname{ID: utils.NewID(), WarehouseID: in.WarehouseID, BusinessDate: day, Scope: in.Scope,
		CategoryID: in.CategoryID, Status: entity.DocDraft, Notes: n, CreatedBy: actorPtr(actor)}, nil
}

func (u *Usecase) createOpname(ctx context.Context, tx *gorm.DB, o *entity.StockOpname) error {
	if _, err := u.checkWarehouse(ctx, tx, o.WarehouseID, "warehouse_id"); err != nil {
		return err
	}
	if err := u.docs.CreateOpname(ctx, tx, o); err != nil {
		if isForeignKeyViolation(err) {
			return invalid("category_id", "not found")
		}
		return internal(ctx, "failed to create stock count", err)
	}
	return nil
}

func (u *Usecase) lockOpname(ctx context.Context, tx *gorm.DB, id string) (*entity.StockOpname, error) {
	o, err := u.docs.GetOpname(ctx, tx, id, true)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read stock count", err)
	}
	if o.Status != entity.DocDraft {
		return nil, errNotDraft()
	}
	return o, nil
}

// CountOpname records counted quantities and removes lines. The system
// quantity is taken when the item is counted, so orders paid before that are
// not differences (RFC 0010 §9).
func (u *Usecase) CountOpname(ctx context.Context, actor, id string, lines []entity.StockLineInput, remove []string) (*entity.StockOpname, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	if len(lines)+len(remove) == 0 {
		return nil, invalid("lines", "nothing to record")
	}
	if len(lines) > maxLines {
		return nil, invalid("lines", "at most 500 lines")
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		o, err := u.lockOpname(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, lineID := range remove {
			if validID(lineID) {
				if err := u.docs.DeleteOpnameLine(ctx, tx, id, lineID); err != nil {
					return internal(ctx, "failed to remove line", err)
				}
			}
		}
		for i := range lines {
			if _, err := u.countLine(ctx, tx, actor, o, i, &lines[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.GetOpname(ctx, id)
}

// countLine records line i of a locked draft with the stock of this moment.
func (u *Usecase) countLine(ctx context.Context, tx *gorm.DB, actor string, o *entity.StockOpname, i int, l *entity.StockLineInput) (*entity.OpnameLine, error) {
	if l.Qty.IsNegative() {
		return nil, invalid(fmt.Sprintf("lines[%d].qty", i), "must be 0 or more")
	}
	r, err := u.resolveLine(ctx, tx, i, l, o.BusinessDate, true, true)
	if err != nil {
		return nil, err
	}
	system, err := u.stock.OnHand(ctx, tx, r.VariantID, o.WarehouseID, r.BatchID)
	if err != nil {
		return nil, internal(ctx, "failed to read stock", err)
	}
	line := &entity.OpnameLine{ID: utils.NewID(), VariantID: r.VariantID, BatchID: r.BatchID, UnitID: r.UnitID,
		Factor: r.Factor, SystemQty: system, CountedQty: l.Qty.Mul(r.Factor).Round(3), CountedAt: clock.Now(),
		CountedBy: actorPtr(actor)}
	if err := u.docs.UpsertOpnameLine(ctx, tx, o.ID, line); err != nil {
		return nil, internal(ctx, "failed to save counted line", err)
	}
	return line, nil
}

func (u *Usecase) OpnameItems(ctx context.Context, id, search string, uncountedOnly bool) ([]entity.OpnameItem, error) {
	o, err := u.GetOpname(ctx, id)
	if err != nil {
		return nil, err
	}
	items, err := u.docs.OpnameItems(ctx, o, strings.TrimSpace(search), uncountedOnly, 200)
	if err != nil {
		return nil, internal(ctx, "failed to list items", err)
	}
	return items, nil
}

// PostOpname adjusts every counted line by its difference; uncounted items
// are left alone.
func (u *Usecase) PostOpname(ctx context.Context, actor, id string) (*entity.StockOpname, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		o, err := u.lockOpname(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(o.Lines) == 0 {
			return invalid("lines", "nothing counted yet")
		}
		if _, err := u.checkWarehouse(ctx, tx, o.WarehouseID, "warehouse_id"); err != nil {
			return err
		}
		ids := make([]string, len(o.Lines))
		for i, l := range o.Lines {
			ids[i] = l.VariantID
		}
		infos, err := u.stock.VariantInfo(ctx, tx, ids)
		if err != nil {
			return internal(ctx, "failed to read variants", err)
		}
		var adjust []stockengine.AdjustLine
		var idx []int
		for i, l := range o.Lines {
			diff := l.Diff()
			if diff.IsZero() {
				continue
			}
			lineID := l.ID
			// Counts are kept in base units, so the movement is too.
			adjust = append(adjust, stockengine.AdjustLine{Positive: diff.Sign() > 0, Line: stockengine.Line{
				LineID: &lineID, VariantID: l.VariantID, WarehouseID: o.WarehouseID, BatchID: l.BatchID,
				UnitID: infos[l.VariantID].BaseUnitID, Factor: decimal.NewFromInt(1), Qty: diff.Abs(),
				ZeroCostIfUnknown: true}})
			idx = append(idx, i)
		}
		number, err := u.numbers.Next(ctx, tx, entity.DocStockOpname, o.BusinessDate)
		if err != nil {
			return internal(ctx, "failed to take document number", err)
		}
		if len(adjust) > 0 {
			ref := u.ref(actor, entity.RefStockOpname, o.ID, number, o.BusinessDate)
			ref.Notes = o.Notes
			posted, err := u.engine.Adjust(ctx, tx, ref, adjust)
			if err != nil {
				return err
			}
			for j, p := range posted {
				cost := p.UnitCost
				o.Lines[idx[j]].UnitCost = &cost
			}
		}
		now := clock.Now()
		o.Number, o.Status, o.PostedBy, o.PostedAt = &number, entity.DocPosted, actorPtr(actor), &now
		if err := u.docs.SetOpnameStatus(ctx, tx, o); err != nil {
			return internal(ctx, "failed to post stock count", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.GetOpname(ctx, id)
}

func (u *Usecase) CancelOpname(ctx context.Context, id string) (*entity.StockOpname, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		o, err := u.lockOpname(ctx, tx, id)
		if err != nil {
			return err
		}
		o.Status = entity.DocCancelled
		return u.docs.SetOpnameStatus(ctx, tx, o)
	})
	if err != nil {
		return nil, err
	}
	return u.GetOpname(ctx, id)
}

func (u *Usecase) DeleteOpname(ctx context.Context, id string) error {
	if !validID(id) {
		return errNotFound()
	}
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.lockOpname(ctx, tx, id); err != nil {
			return err
		}
		if err := u.docs.DeleteOpname(ctx, tx, id); err != nil {
			return internal(ctx, "failed to delete stock count", err)
		}
		return nil
	})
}
