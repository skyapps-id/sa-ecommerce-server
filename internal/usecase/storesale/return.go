package storesale

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/usecase/stockengine"
	"sa-ecommerce/server/internal/utils"
)

// piece is some of a sold line, at the batch and cost it left with.
type piece struct {
	batchID  *string
	qty      decimal.Decimal
	unitCost decimal.Decimal
}

func (p piece) cost() decimal.Decimal { return p.qty.Mul(p.unitCost).Round(2) }

// pieces takes qty base units of a line out of the movements that issued it,
// after the first skip ones, which came back before.
func pieces(moves []entity.Movement, lineID string, skip, qty decimal.Decimal) []piece {
	var out []piece
	for _, m := range moves {
		if m.MovementType != entity.MoveIssue || m.ReferenceLineID == nil || *m.ReferenceLineID != lineID {
			continue
		}
		have := m.QtyBase.Neg()
		passed := decimal.Min(skip, have)
		skip = skip.Sub(passed)
		take := decimal.Min(qty, have.Sub(passed))
		if take.Sign() <= 0 {
			continue
		}
		qty = qty.Sub(take)
		out = append(out, piece{batchID: m.BatchID, qty: take, unitCost: m.UnitCost})
	}
	return out
}

func (u *Usecase) Return(ctx context.Context, actor, id string, in entity.StoreSaleReturnInput) (*entity.StoreSale, error) {
	if in.ClientID == "" || len(in.ClientID) > 100 {
		return nil, invalid("client_id", "required, at most 100 characters")
	}
	reason, err := required("reason", in.Reason)
	if err != nil {
		return nil, err
	}
	if len(in.Lines) == 0 {
		return nil, invalid("lines", "at least one line")
	}
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		// The sale is locked, so its returns go one at a time.
		s, err := u.lockPosted(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, r := range s.Returns {
			if r.ClientID == in.ClientID {
				return nil
			}
		}
		if _, err := u.warehouse(ctx, tx, s.WarehouseID); err != nil {
			return err
		}
		now := clock.Now()
		r := &entity.StoreSaleReturn{ID: utils.NewID(), ClientID: in.ClientID, StoreSaleID: s.ID, WarehouseID: s.WarehouseID,
			BusinessDate: clock.Today(), Reason: reason, CreatedBy: actorPtr(actor), CreatedAt: now}
		back, err := u.returnLines(ctx, tx, s, r, in.Lines)
		if err != nil {
			return err
		}
		// What is still owed goes first; only what was paid can be paid back.
		r.DebtAmount = decimal.Min(s.OwedAmount, r.TotalAmount)
		out := r.TotalAmount.Sub(r.DebtAmount)
		if out.IsPositive() || s.PaymentMethod != entity.StorePayCredit {
			a, err := u.account(ctx, tx, in.CashAccountID, s.BranchID)
			if err != nil {
				return err
			}
			r.CashAccountID = a.ID
		}
		if r.Number, err = u.Numbers.Next(ctx, tx, entity.DocStoreSaleReturn, r.BusinessDate); err != nil {
			return internal(ctx, "failed to take document number", err)
		}
		if len(back) > 0 {
			if _, err := u.Engine.Receive(ctx, tx, stockengine.Ref{Type: entity.RefStoreSaleReturn, ID: r.ID, Number: r.Number,
				OccurredAt: now, BusinessDate: r.BusinessDate, UserID: actorPtr(actor), Notes: note("Retur "+*s.Number, s.BuyerName)},
				entity.MoveReturnIn, back); err != nil {
				return err
			}
		}
		if err := u.Repo.CreateReturn(ctx, tx, r); err != nil {
			return internal(ctx, "failed to save the return", err)
		}
		if err := u.syncPoints(ctx, tx, s.ID); err != nil {
			return err
		}
		if err := u.Journals.Post(ctx, tx, entity.LedgerStoreReturn, r.ID); err != nil {
			return err
		}
		if out.IsZero() {
			return nil
		}
		_, err = u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefStoreSaleReturn, ID: r.ID, Number: r.Number,
			BusinessDate: r.BusinessDate, UserID: actorPtr(actor), Notes: note("Retur "+*s.Number, s.BuyerName)},
			[]cashengine.Posting{{AccountID: r.CashAccountID, Type: entity.CashCustomerRefund, Amount: out.Neg()}})
		return err
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, id)
}

// returnLines fills r with what comes back and gives the stock to receive.
func (u *Usecase) returnLines(ctx context.Context, tx *gorm.DB, s *entity.StoreSale, r *entity.StoreSaleReturn,
	in []entity.StoreSaleReturnLineInput) ([]stockengine.Line, error) {
	moves, err := u.Stock.MovementsByReference(ctx, tx, entity.RefStoreSale, s.ID)
	if err != nil {
		return nil, internal(ctx, "failed to read stock movements", err)
	}
	sold := make(map[string]*entity.StoreSaleLine, len(s.Lines))
	for i := range s.Lines {
		sold[s.Lines[i].ID] = &s.Lines[i]
	}
	var back []stockengine.Line
	for i, x := range in {
		field := fmt.Sprintf("lines[%d]", i)
		l := sold[x.SaleLineID]
		if l == nil {
			return nil, invalid(field+".line_id", "not a line of this sale")
		}
		// Each line once, so its share is not rounded twice.
		delete(sold, x.SaleLineID)
		_, allowDecimal, ok, err := u.Stock.UnitFactor(ctx, tx, l.VariantID, l.UnitID)
		if err != nil {
			return nil, internal(ctx, "failed to read unit", err)
		}
		// A unit taken off the product since then still counts as it did.
		if err := validQty(field+".qty", x.Qty, allowDecimal || !ok); err != nil {
			return nil, err
		}
		if left := l.Qty.Sub(l.ReturnedQty); x.Qty.GreaterThan(left) {
			return nil, apperror.New(apperror.ReturnQtyExceeded, "more than what is left of this line").
				WithDetails(map[string]string{"line": field, "left": left.String()})
		}
		ln := entity.StoreSaleReturnLine{ID: utils.NewID(), LineNumber: i + 1, SaleLineID: l.ID, Qty: x.Qty, Restock: x.Restock,
			LineAmount: l.Refund(x.Qty)}
		skip := l.ReturnedQty.Mul(l.Factor).Round(3)
		for _, p := range pieces(moves, l.ID, skip, l.ReturnedQty.Add(x.Qty).Mul(l.Factor).Round(3).Sub(skip)) {
			ln.CogsAmount = ln.CogsAmount.Add(p.cost())
			if x.Restock {
				cost := p.unitCost
				back = append(back, stockengine.Line{LineID: &ln.ID, VariantID: l.VariantID, WarehouseID: s.WarehouseID,
					BatchID: p.batchID, Factor: decimal.NewFromInt(1), Qty: p.qty, UnitCost: &cost})
			}
		}
		r.TotalAmount, r.CogsAmount = r.TotalAmount.Add(ln.LineAmount), r.CogsAmount.Add(ln.CogsAmount)
		if !x.Restock {
			r.WrittenOffAmount = r.WrittenOffAmount.Add(ln.CogsAmount)
		}
		r.Lines = append(r.Lines, ln)
	}
	return back, nil
}
