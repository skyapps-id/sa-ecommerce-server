package purchasing

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/usecase/stockengine"
	"sa-ecommerce/server/internal/utils"
)

func (u *Usecase) ListReturns(ctx context.Context, f entity.StockDocFilter) (*entity.PurchaseReturnList, error) {
	pageOf(&f.Page, &f.Limit)
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "draft, posted or cancelled")
		}
	}
	if f.WarehouseID != "" && !validID(f.WarehouseID) {
		return nil, invalid("warehouse_id", "unknown warehouse")
	}
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.Repo.ListReturns(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list purchase returns", err)
	}
	return out, nil
}

func (u *Usecase) GetReturn(ctx context.Context, id string) (*entity.PurchaseReturn, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	r, err := u.Repo.GetReturn(ctx, nil, id, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read purchase return", err)
	}
	return r, nil
}

func (u *Usecase) buildReturn(ctx context.Context, tx *gorm.DB, id string, in entity.PurchaseReturnInput) (*entity.PurchaseReturn, error) {
	if err := lineCount(len(in.Lines)); err != nil {
		return nil, err
	}
	if !in.Settlement.Valid() {
		return nil, invalid("settlement", "reduce_debt, cash_refund or replacement")
	}
	sup, err := u.activeSupplier(ctx, tx, in.SupplierID)
	if err != nil {
		return nil, err
	}
	if err := u.checkWarehouse(ctx, tx, in.WarehouseID); err != nil {
		return nil, err
	}
	d, err := businessDate(in.BusinessDate)
	if err != nil {
		return nil, err
	}
	r := &entity.PurchaseReturn{ID: id, SupplierID: sup.ID, Supplier: sup.Name, WarehouseID: in.WarehouseID,
		BusinessDate: d, Settlement: in.Settlement, Status: entity.DocDraft}
	if r.Notes, err = text("notes", in.Notes, maxNotesLen); err != nil {
		return nil, err
	}
	if in.PurchaseID != nil && *in.PurchaseID != "" {
		if !validID(*in.PurchaseID) {
			return nil, invalid("purchase_id", "unknown purchase")
		}
		p, err := u.Repo.GetPurchase(ctx, tx, *in.PurchaseID, false)
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (p.Status != entity.PurchasePosted ||
			p.SupplierID == nil || *p.SupplierID != sup.ID)) {
			return nil, invalid("purchase_id", "a posted purchase of this supplier")
		}
		if err != nil {
			return nil, internal(ctx, "failed to read purchase", err)
		}
		r.PurchaseID = &p.ID
	}
	if in.Settlement == entity.SettleCashRefund {
		a, err := u.activeAccount(ctx, tx, in.RefundCashAccountID, "refund_cash_account_id")
		if err != nil {
			return nil, err
		}
		r.RefundCashAccountID, r.RefundCashAccount = &a.ID, a.Name
	}
	ids := make([]string, len(in.Lines))
	for i, l := range in.Lines {
		ids[i] = l.VariantID
	}
	last, err := u.Repo.LastPurchaseCosts(ctx, tx, ids)
	if err != nil {
		return nil, internal(ctx, "failed to read purchase prices", err)
	}
	for i := range in.Lines {
		l := &in.Lines[i]
		field := fmt.Sprintf("lines[%d]", i)
		info, unitID, factor, err := u.unitOf(ctx, tx, field, l.VariantID, l.UnitID, l.Qty)
		if err != nil {
			return nil, err
		}
		ln := entity.PurchaseReturnLine{ID: utils.NewID(), LineNumber: i + 1, VariantID: l.VariantID, UnitID: unitID,
			Factor: factor, Qty: l.Qty}
		if info.LotTracked {
			if l.BatchID == nil || !validID(*l.BatchID) {
				return nil, apperror.New(apperror.BatchRequired, "choose the batch to return").
					WithDetails(map[string]string{"sku": info.SKU, "line": field})
			}
			b, err := u.Stock.GetBatch(ctx, tx, *l.BatchID)
			if err != nil || b.VariantID != l.VariantID {
				return nil, invalid(field+".batch_id", "unknown batch")
			}
			ln.BatchID = &b.ID
			ln.Item.BatchCode, ln.Item.ExpiryDate = b.BatchCode, &b.ExpiryDate
		}
		switch {
		case l.UnitValue != nil:
			ln.UnitValue = *l.UnitValue
		case r.PurchaseID != nil:
			base, err := u.Repo.PurchaseLinePrice(ctx, tx, *r.PurchaseID, l.VariantID)
			if err != nil {
				return nil, internal(ctx, "failed to read purchase price", err)
			}
			if base != nil {
				ln.UnitValue = base.Mul(factor).Round(2)
			} else if c, ok := last[l.VariantID]; ok {
				ln.UnitValue = c.Mul(factor).Round(2)
			}
		default:
			if c, ok := last[l.VariantID]; ok {
				ln.UnitValue = c.Mul(factor).Round(2)
			}
		}
		if ln.UnitValue.IsNegative() || !ln.UnitValue.Equal(ln.UnitValue.Truncate(2)) {
			return nil, invalid(field+".unit_value", "not below 0, at most 2 decimals")
		}
		ln.LineAmount = round(ln.Qty.Mul(ln.UnitValue))
		r.TotalAmount = r.TotalAmount.Add(ln.LineAmount)
		ln.Item.ProductID, ln.Item.ProductName, ln.Item.SKU, ln.Item.VariantLabel, ln.Item.LotTracked =
			info.ProductID, info.ProductName, info.SKU, info.VariantLabel, info.LotTracked
		r.Lines = append(r.Lines, ln)
	}
	return r, nil
}

func (u *Usecase) lockReturn(ctx context.Context, tx *gorm.DB, id string) (*entity.PurchaseReturn, error) {
	r, err := u.Repo.GetReturn(ctx, tx, id, true)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read purchase return", err)
	}
	if r.Status != entity.DocDraft {
		return nil, errNotDraft()
	}
	return r, nil
}

func (u *Usecase) SaveReturn(ctx context.Context, actor, id string, in entity.PurchaseReturnInput) (*entity.PurchaseReturn, error) {
	create := id == ""
	if create {
		id = utils.NewID()
	} else if !validID(id) {
		return nil, errNotFound()
	}
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if !create {
			if _, err := u.lockReturn(ctx, tx, id); err != nil {
				return err
			}
		}
		r, err := u.buildReturn(ctx, tx, id, in)
		if err != nil {
			return err
		}
		r.CreatedBy = actorPtr(actor)
		if err := u.Repo.SaveReturn(ctx, tx, r, create); err != nil {
			return internal(ctx, "failed to save purchase return", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.GetReturn(ctx, id)
}

func returnInput(r *entity.PurchaseReturn) entity.PurchaseReturnInput {
	d := r.BusinessDate
	in := entity.PurchaseReturnInput{SupplierID: r.SupplierID, WarehouseID: r.WarehouseID, PurchaseID: r.PurchaseID,
		BusinessDate: &d, Settlement: r.Settlement, RefundCashAccountID: r.RefundCashAccountID, Notes: r.Notes,
		Lines: make([]entity.PurchaseReturnLineInput, len(r.Lines))}
	for i, l := range r.Lines {
		v := l.UnitValue
		in.Lines[i] = entity.PurchaseReturnLineInput{VariantID: l.VariantID, UnitID: l.UnitID, BatchID: l.BatchID,
			Qty: l.Qty, UnitValue: &v}
	}
	return in
}

// PostReturn sends the stock back (return_out at its cost) and settles the
// value: less debt, money back, or nothing until the replacement comes.
func (u *Usecase) PostReturn(ctx context.Context, actor, id string) (*entity.PurchaseReturn, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		draft, err := u.lockReturn(ctx, tx, id)
		if err != nil {
			return err
		}
		r, err := u.buildReturn(ctx, tx, id, returnInput(draft))
		if err != nil {
			return err
		}
		number, err := u.Numbers.Next(ctx, tx, entity.DocPurchaseReturn, r.BusinessDate)
		if err != nil {
			return internal(ctx, "failed to take document number", err)
		}
		lines := make([]stockengine.Line, len(r.Lines))
		for i := range r.Lines {
			l := &r.Lines[i]
			lineID := l.ID
			lines[i] = stockengine.Line{LineID: &lineID, VariantID: l.VariantID, WarehouseID: r.WarehouseID,
				BatchID: l.BatchID, UnitID: l.UnitID, Factor: l.Factor, Qty: l.Qty}
		}
		ref := stockengine.Ref{Type: entity.RefPurchaseReturn, ID: r.ID, Number: number, OccurredAt: clock.Now(),
			BusinessDate: r.BusinessDate, UserID: actorPtr(actor), Notes: r.Supplier}
		posted, err := u.Engine.Issue(ctx, tx, ref, entity.MoveReturnOut, lines, nil)
		if err != nil {
			return err
		}
		for i := range r.Lines {
			c := posted[i].UnitCost
			r.Lines[i].UnitCostBase = &c
			r.CogsAmount = r.CogsAmount.Add(posted[i].Cost)
		}
		if err := u.settle(ctx, tx, actor, r, number); err != nil {
			return err
		}
		now := clock.Now()
		r.Number, r.Status, r.PostedBy, r.PostedAt = &number, entity.DocPosted, actorPtr(actor), &now
		if err := u.Repo.SetReturnPosted(ctx, tx, r); err != nil {
			return internal(ctx, "failed to post purchase return", err)
		}
		return u.Journals.Post(ctx, tx, entity.LedgerPurchaseReturn, r.ID)
	})
	if err != nil {
		return nil, err
	}
	return u.GetReturn(ctx, id)
}

func (u *Usecase) settle(ctx context.Context, tx *gorm.DB, actor string, r *entity.PurchaseReturn, number string) error {
	if r.TotalAmount.Sign() <= 0 {
		return nil
	}
	switch r.Settlement {
	case entity.SettleReduceDebt:
		in := entity.SupplierPaymentInput{ClientID: "return:" + r.ID, SupplierID: r.SupplierID,
			BusinessDate: &r.BusinessDate, Method: entity.MethodReturn, Reference: number, Amount: r.TotalAmount,
			Notes: "Retur pembelian " + number}
		if r.PurchaseID != nil {
			// The returned goods' own purchase is relieved first.
			open, err := u.Repo.LockOpenPurchases(ctx, tx, r.SupplierID)
			if err != nil {
				return internal(ctx, "failed to read open purchases", err)
			}
			left := r.TotalAmount
			for _, first := range []bool{true, false} {
				for _, p := range open {
					if (p.ID == *r.PurchaseID) != first || left.Sign() <= 0 {
						continue
					}
					take := decimal.Min(left, p.TotalAmount.Sub(p.PaidAmount))
					in.Allocations = append(in.Allocations, entity.PaymentAllocationInput{PurchaseID: p.ID, Amount: take})
					left = left.Sub(take)
				}
			}
			if left.Sign() > 0 {
				return debtTooSmall(r.TotalAmount.Sub(left))
			}
		}
		p, err := u.pay(ctx, tx, actor, in, nil)
		if err != nil {
			var ae *apperror.AppError
			if errors.As(err, &ae) && ae.BizCode == apperror.PaymentExceedsDebt {
				return debtTooSmall(decimal.Zero)
			}
			return err
		}
		r.SupplierPaymentID = &p.ID
	case entity.SettleCashRefund:
		_, err := u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefPurchaseReturn, ID: r.ID, Number: number,
			BusinessDate: r.BusinessDate, UserID: actorPtr(actor), Notes: "Uang retur dari " + r.Supplier},
			[]cashengine.Posting{{AccountID: *r.RefundCashAccountID, Type: entity.CashSupplierRefund,
				Amount: r.TotalAmount}})
		return err
	}
	return nil
}

func debtTooSmall(debt decimal.Decimal) error {
	return apperror.New(apperror.PaymentExceedsDebt,
		"the supplier is owed less than this return; choose money back instead").
		WithDetails(map[string]string{"debt": money.String(debt)})
}

func (u *Usecase) CancelReturn(ctx context.Context, id string) (*entity.PurchaseReturn, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.lockReturn(ctx, tx, id); err != nil {
			return err
		}
		return u.Repo.SetReturnStatus(ctx, tx, id, entity.DocCancelled)
	})
	if err != nil {
		return nil, err
	}
	return u.GetReturn(ctx, id)
}

func (u *Usecase) DeleteReturn(ctx context.Context, id string) error {
	if !validID(id) {
		return errNotFound()
	}
	return u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.lockReturn(ctx, tx, id); err != nil {
			return err
		}
		if err := u.Repo.DeleteReturn(ctx, tx, id); err != nil {
			return internal(ctx, "failed to delete purchase return", err)
		}
		return nil
	})
}
