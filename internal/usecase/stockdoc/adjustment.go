package stockdoc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/usecase/stockengine"
	"sa-ecommerce/server/internal/utils"
)

func (u *Usecase) ListAdjustments(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error) {
	if err := paging(&f); err != nil {
		return nil, err
	}
	out, err := u.docs.ListAdjustments(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list adjustments", err)
	}
	return out, nil
}

func (u *Usecase) GetAdjustment(ctx context.Context, id string) (*entity.StockAdjustment, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	a, err := u.docs.GetAdjustment(ctx, nil, id, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read adjustment", err)
	}
	return a, nil
}

func (u *Usecase) SaveAdjustment(ctx context.Context, actor, id string, in entity.AdjustmentInput) (*entity.StockAdjustment, error) {
	create := id == ""
	if create {
		id = utils.NewID()
	} else if !validID(id) {
		return nil, errNotFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if !create {
			if _, err := u.lockAdjustment(ctx, tx, id); err != nil {
				return err
			}
		}
		a, err := u.buildAdjustment(ctx, tx, id, actor, in)
		if err != nil {
			return err
		}
		if err := u.docs.SaveAdjustment(ctx, tx, a, create); err != nil {
			return internal(ctx, "failed to save adjustment", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.GetAdjustment(ctx, id)
}

func (u *Usecase) buildAdjustment(ctx context.Context, tx *gorm.DB, id, actor string, in entity.AdjustmentInput) (*entity.StockAdjustment, error) {
	if err := lineCount(len(in.Lines)); err != nil {
		return nil, err
	}
	if _, err := u.checkWarehouse(ctx, tx, in.WarehouseID, "warehouse_id"); err != nil {
		return nil, err
	}
	day, err := businessDate(in.BusinessDate)
	if err != nil {
		return nil, err
	}
	n, err := notes(in.Notes)
	if err != nil {
		return nil, err
	}
	a := &entity.StockAdjustment{ID: id, WarehouseID: in.WarehouseID, BusinessDate: day, Status: entity.DocDraft,
		Notes: n, CreatedBy: actorPtr(actor)}
	for i := range in.Lines {
		l, err := u.adjustmentLine(ctx, tx, i, &in.Lines[i], day)
		if err != nil {
			return nil, err
		}
		a.Lines = append(a.Lines, *l)
	}
	return a, nil
}

// adjustmentLine checks line i of an adjustment dated day.
func (u *Usecase) adjustmentLine(ctx context.Context, tx *gorm.DB, i int, l *entity.StockLineInput, day time.Time) (*entity.AdjustmentLine, error) {
	field := fmt.Sprintf("lines[%d]", i)
	if !l.Reason.Valid() {
		return nil, invalid(field+".reason", "opening, found, loss, damage, scrap or expiry")
	}
	r, err := u.resolveLine(ctx, tx, i, l, day, l.Reason.Positive(), false)
	if err != nil {
		return nil, err
	}
	if l.UnitCost != nil && (l.UnitCost.IsNegative() || !l.Reason.Positive()) {
		return nil, invalid(field+".unit_cost", "only for stock coming in, and not below 0")
	}
	qty := l.Qty.Abs()
	if !l.Reason.Positive() {
		qty = qty.Neg()
	}
	ln, err := notes(l.Notes)
	if err != nil {
		return nil, invalid(field+".notes", "at most 500 characters")
	}
	return &entity.AdjustmentLine{ID: utils.NewID(), LineNumber: i + 1, VariantID: r.VariantID, BatchID: r.BatchID,
		UnitID: r.UnitID, Factor: r.Factor, Reason: l.Reason, Qty: qty, UnitCost: l.UnitCost, Notes: ln}, nil
}

func (u *Usecase) lockAdjustment(ctx context.Context, tx *gorm.DB, id string) (*entity.StockAdjustment, error) {
	a, err := u.docs.GetAdjustment(ctx, tx, id, true)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read adjustment", err)
	}
	if a.Status != entity.DocDraft {
		return nil, errNotDraft()
	}
	return a, nil
}

func (u *Usecase) PostAdjustment(ctx context.Context, actor, id string) (*entity.StockAdjustment, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		a, err := u.lockAdjustment(ctx, tx, id)
		if err != nil {
			return err
		}
		return u.post(ctx, tx, actor, a)
	})
	if err != nil {
		return nil, err
	}
	return u.GetAdjustment(ctx, id)
}

// post moves the stock and numbers a locked draft in the caller's transaction.
func (u *Usecase) post(ctx context.Context, tx *gorm.DB, actor string, a *entity.StockAdjustment) error {
	if _, err := u.checkWarehouse(ctx, tx, a.WarehouseID, "warehouse_id"); err != nil {
		return err
	}
	return u.book(ctx, tx, actor, a)
}

// OpenStock brings stock in as opening stock, one document per warehouse and
// maxLines lines. A warehouse that is switched off keeps its stock too.
func (u *Usecase) OpenStock(ctx context.Context, tx *gorm.DB, actor, note string, cells []entity.StockCell) error {
	for len(cells) > 0 {
		n := 1
		for n < min(len(cells), maxLines) && cells[n].WarehouseID == cells[0].WarehouseID {
			n++
		}
		a := &entity.StockAdjustment{ID: utils.NewID(), WarehouseID: cells[0].WarehouseID, BusinessDate: clock.Today(),
			Status: entity.DocDraft, Notes: note, CreatedBy: actorPtr(actor)}
		for i, c := range cells[:n] {
			a.Lines = append(a.Lines, entity.AdjustmentLine{ID: utils.NewID(), LineNumber: i + 1, VariantID: c.VariantID,
				BatchID: c.BatchID, UnitID: c.UnitID, Factor: decimal.NewFromInt(1), Reason: entity.ReasonOpening,
				Qty: c.Qty, UnitCost: &c.UnitCost})
		}
		if err := u.docs.SaveAdjustment(ctx, tx, a, true); err != nil {
			return internal(ctx, "failed to save opening stock", err)
		}
		if err := u.book(ctx, tx, actor, a); err != nil {
			return err
		}
		cells = cells[n:]
	}
	return nil
}

func (u *Usecase) book(ctx context.Context, tx *gorm.DB, actor string, a *entity.StockAdjustment) error {
	lines := make([]stockengine.AdjustLine, len(a.Lines))
	for i, l := range a.Lines {
		lineID := l.ID
		line := stockengine.Line{LineID: &lineID, VariantID: l.VariantID, WarehouseID: a.WarehouseID, BatchID: l.BatchID,
			UnitID: l.UnitID, Factor: l.Factor, Qty: l.Qty.Abs()}
		if l.UnitCost != nil {
			// Costs are entered per line unit; the engine wants them per base unit.
			perBase := l.UnitCost.Div(l.Factor).Round(4)
			line.UnitCost = &perBase
		}
		lines[i] = stockengine.AdjustLine{Line: line, Positive: l.Reason.Positive()}
	}
	number, err := u.numbers.Next(ctx, tx, entity.DocStockAdjustment, a.BusinessDate)
	if err != nil {
		return internal(ctx, "failed to take document number", err)
	}
	ref := u.ref(actor, entity.RefStockAdjustment, a.ID, number, a.BusinessDate)
	ref.Notes = a.Notes
	if _, err := u.engine.Adjust(ctx, tx, ref, lines); err != nil {
		return err
	}
	now := clock.Now()
	a.Number, a.Status, a.PostedBy, a.PostedAt = &number, entity.DocPosted, actorPtr(actor), &now
	if err := u.docs.SetAdjustmentStatus(ctx, tx, a); err != nil {
		return internal(ctx, "failed to post adjustment", err)
	}
	return nil
}

func (u *Usecase) CancelAdjustment(ctx context.Context, id string) (*entity.StockAdjustment, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		a, err := u.lockAdjustment(ctx, tx, id)
		if err != nil {
			return err
		}
		a.Status = entity.DocCancelled
		return u.docs.SetAdjustmentStatus(ctx, tx, a)
	})
	if err != nil {
		return nil, err
	}
	return u.GetAdjustment(ctx, id)
}

func (u *Usecase) DeleteAdjustment(ctx context.Context, id string) error {
	if !validID(id) {
		return errNotFound()
	}
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.lockAdjustment(ctx, tx, id); err != nil {
			return err
		}
		if err := u.docs.DeleteAdjustment(ctx, tx, id); err != nil {
			return internal(ctx, "failed to delete adjustment", err)
		}
		return nil
	})
}

// QuickAdjust makes and posts a one-line adjustment: the product page's
// "Atur stok". An empty warehouse means the
// chosen branch's online one.
func (u *Usecase) QuickAdjust(ctx context.Context, actor, warehouseID string, line entity.StockLineInput) (*entity.StockAdjustment, error) {
	id := utils.NewID()
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if strings.TrimSpace(warehouseID) == "" {
			online, err := u.stock.OnlineWarehouseID(ctx, tx, branch.Default(ctx))
			if err != nil {
				return internal(ctx, "failed to read the online warehouse", err)
			}
			warehouseID = online
		}
		a, err := u.buildAdjustment(ctx, tx, id, actor, entity.AdjustmentInput{
			WarehouseID: warehouseID, Notes: line.Notes, Lines: []entity.StockLineInput{line},
		})
		if err != nil {
			return err
		}
		if err := u.docs.SaveAdjustment(ctx, tx, a, true); err != nil {
			return internal(ctx, "failed to save adjustment", err)
		}
		return u.post(ctx, tx, actor, a)
	})
	if err != nil {
		return nil, err
	}
	return u.GetAdjustment(ctx, id)
}

// PostOpening posts the starting stock of new variants as one opening
// adjustment in the chosen branch's online warehouse, inside the caller's transaction (the
// product save). Each line carries its cost per base unit; none means 0.
func (u *Usecase) PostOpening(ctx context.Context, tx *gorm.DB, actor string, lines []entity.StockLineInput) error {
	if len(lines) == 0 {
		return nil
	}
	wh, err := u.stock.OnlineWarehouseID(ctx, tx, branch.Default(ctx))
	if err != nil {
		return internal(ctx, "failed to read the online warehouse", err)
	}
	for i := range lines {
		lines[i].Reason = entity.ReasonOpening
		if lines[i].UnitCost == nil {
			zero := decimal.Zero
			lines[i].UnitCost = &zero
		}
	}
	a, err := u.buildAdjustment(ctx, tx, utils.NewID(), actor, entity.AdjustmentInput{
		WarehouseID: wh, Notes: "Stok awal produk", Lines: lines,
	})
	if err != nil {
		return err
	}
	if err := u.docs.SaveAdjustment(ctx, tx, a, true); err != nil {
		return internal(ctx, "failed to save adjustment", err)
	}
	return u.post(ctx, tx, actor, a)
}
