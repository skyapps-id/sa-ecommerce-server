package stockdoc

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/usecase/stockengine"
	"sa-ecommerce/server/internal/utils"
)

func (u *Usecase) ListTransfers(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error) {
	if err := paging(&f); err != nil {
		return nil, err
	}
	out, err := u.docs.ListTransfers(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list transfers", err)
	}
	return out, nil
}

func (u *Usecase) GetTransfer(ctx context.Context, id string) (*entity.StockTransfer, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	t, err := u.docs.GetTransfer(ctx, nil, id, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read transfer", err)
	}
	return t, nil
}

func (u *Usecase) lockTransfer(ctx context.Context, tx *gorm.DB, id string) (*entity.StockTransfer, error) {
	t, err := u.docs.GetTransfer(ctx, tx, id, true)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read transfer", err)
	}
	if t.Status != entity.DocDraft {
		return nil, errNotDraft()
	}
	return t, nil
}

func (u *Usecase) SaveTransfer(ctx context.Context, actor, id string, in entity.TransferInput) (*entity.StockTransfer, error) {
	create := id == ""
	if create {
		id = utils.NewID()
	} else if !validID(id) {
		return nil, errNotFound()
	}
	if err := lineCount(len(in.Lines)); err != nil {
		return nil, err
	}
	if in.SourceID != "" && in.SourceID == in.DestID {
		return nil, invalid("dest_warehouse_id", "must differ from the source")
	}
	day, err := businessDate(in.BusinessDate)
	if err != nil {
		return nil, err
	}
	n, err := notes(in.Notes)
	if err != nil {
		return nil, err
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if !create {
			if _, err := u.lockTransfer(ctx, tx, id); err != nil {
				return err
			}
		}
		if _, err := u.checkWarehouse(ctx, tx, in.SourceID, "source_warehouse_id"); err != nil {
			return err
		}
		if _, err := u.checkWarehouse(ctx, tx, in.DestID, "dest_warehouse_id"); err != nil {
			return err
		}
		t := &entity.StockTransfer{ID: id, SourceID: in.SourceID, DestID: in.DestID, BusinessDate: day,
			Status: entity.DocDraft, Notes: n, CreatedBy: actorPtr(actor)}
		for i := range in.Lines {
			l := &in.Lines[i]
			// Batches already exist at the source: no new batch here.
			r, err := u.resolveLine(ctx, tx, i, l, day, false, false)
			if err != nil {
				return err
			}
			t.Lines = append(t.Lines, entity.TransferLine{ID: utils.NewID(), LineNumber: i + 1, VariantID: r.VariantID,
				BatchID: r.BatchID, UnitID: r.UnitID, Factor: r.Factor, Qty: l.Qty.Abs()})
		}
		if err := u.docs.SaveTransfer(ctx, tx, t, create); err != nil {
			return internal(ctx, "failed to save transfer", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.GetTransfer(ctx, id)
}

func (u *Usecase) PostTransfer(ctx context.Context, actor, id string) (*entity.StockTransfer, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		t, err := u.lockTransfer(ctx, tx, id)
		if err != nil {
			return err
		}
		from, err := u.checkWarehouse(ctx, tx, t.SourceID, "source_warehouse_id")
		if err != nil {
			return err
		}
		to, err := u.checkWarehouse(ctx, tx, t.DestID, "dest_warehouse_id")
		if err != nil {
			return err
		}
		lines := make([]stockengine.TransferLine, len(t.Lines))
		for i, l := range t.Lines {
			lineID := l.ID
			lines[i] = stockengine.TransferLine{DestWarehouseID: t.DestID, Line: stockengine.Line{LineID: &lineID,
				VariantID: l.VariantID, WarehouseID: t.SourceID, BatchID: l.BatchID, UnitID: l.UnitID,
				Factor: l.Factor, Qty: l.Qty}}
		}
		number, err := u.numbers.Next(ctx, tx, entity.DocStockTransfer, t.BusinessDate)
		if err != nil {
			return internal(ctx, "failed to take document number", err)
		}
		ref := u.ref(actor, entity.RefStockTransfer, t.ID, number, t.BusinessDate)
		ref.Notes = t.Notes
		posted, err := u.engine.Transfer(ctx, tx, ref, lines)
		if err != nil {
			return err
		}
		for i, p := range posted {
			cost := p.UnitCost
			t.Lines[i].UnitCost = &cost
		}
		now := clock.Now()
		t.Number, t.Status, t.PostedBy, t.PostedAt = &number, entity.DocPosted, actorPtr(actor), &now
		if err := u.docs.SetTransferStatus(ctx, tx, t); err != nil {
			return internal(ctx, "failed to post transfer", err)
		}
		if from.BranchID == to.BranchID {
			return nil // Nobody's stock changed.
		}
		return u.journals.Post(ctx, tx, entity.LedgerStockTransfer, t.ID)
	})
	if err != nil {
		return nil, err
	}
	return u.GetTransfer(ctx, id)
}

func (u *Usecase) CancelTransfer(ctx context.Context, id string) (*entity.StockTransfer, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		t, err := u.lockTransfer(ctx, tx, id)
		if err != nil {
			return err
		}
		t.Status = entity.DocCancelled
		return u.docs.SetTransferStatus(ctx, tx, t)
	})
	if err != nil {
		return nil, err
	}
	return u.GetTransfer(ctx, id)
}

func (u *Usecase) DeleteTransfer(ctx context.Context, id string) error {
	if !validID(id) {
		return errNotFound()
	}
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.lockTransfer(ctx, tx, id); err != nil {
			return err
		}
		if err := u.docs.DeleteTransfer(ctx, tx, id); err != nil {
			return internal(ctx, "failed to delete transfer", err)
		}
		return nil
	})
}
