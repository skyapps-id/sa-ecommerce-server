package stockengine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

var _ usecase.OrderStock = (*Orders)(nil)

// Orders posts online orders through the engine (RFC 0010 §7): checkout
// reserves in the online warehouse of the order's branch, payment issues exactly the reserved
// cells, and a paid order cancelled with restock is reversed.
type Orders struct{ e *Engine }

func NewOrders(e *Engine) *Orders { return &Orders{e: e} }

func orderRef(o *entity.Order) Ref {
	now := clock.Now()
	return Ref{Type: entity.RefOrder, ID: o.ID, Number: o.OrderNo, OccurredAt: now, BusinessDate: clock.BusinessDate(now)}
}

func (x *Orders) Reserve(ctx context.Context, tx *gorm.DB, o *entity.Order) (string, error) {
	wh, err := x.e.repo.OnlineWarehouseID(ctx, tx, o.BranchID)
	if err != nil {
		return "", internal(ctx, "failed to read the online warehouse", err)
	}
	ids := make([]string, len(o.Items))
	lines := make([]Line, len(o.Items))
	for i, it := range o.Items {
		ids[i] = it.VariantID
		lineID := it.ID
		lines[i] = Line{LineID: &lineID, VariantID: it.VariantID, WarehouseID: wh, Factor: decimal.NewFromInt(1),
			Qty: decimal.NewFromInt(int64(it.Quantity))}
	}
	info, err := x.e.repo.VariantInfo(ctx, tx, ids)
	if err != nil {
		return "", internal(ctx, "failed to read variants", err)
	}
	for _, it := range o.Items {
		if v, ok := info[it.VariantID]; !ok || !v.IsActive {
			return it.VariantID, nil
		}
	}
	allocs, err := x.e.Reserve(ctx, tx, orderRef(o), lines)
	if short, ok := shortOf(err); ok {
		if short == "" {
			// Short without a known variant (only expired stock left): name the first.
			short = o.Items[0].VariantID
		}
		return short, nil
	}
	if err != nil {
		return "", err
	}
	rows := make([]entity.OrderAllocation, len(allocs))
	for i, a := range allocs {
		rows[i] = entity.OrderAllocation{ID: utils.NewID(), OrderItemID: o.Items[a.Line].ID, VariantID: a.VariantID,
			WarehouseID: a.WarehouseID, BatchID: a.BatchID, QtyBase: a.QtyBase}
	}
	if err := x.e.repo.SaveAllocations(ctx, tx, rows); err != nil {
		return "", internal(ctx, "failed to save reservation", err)
	}
	return "", nil
}

// shortOf reads the first short variant out of INSUFFICIENT_STOCK; an order
// whose only stock left is expired is short too.
func shortOf(err error) (string, bool) {
	var ae *apperror.AppError
	if !errors.As(err, &ae) {
		return "", false
	}
	switch ae.BizCode {
	case apperror.InsufficientStock:
		var lines []Shortage
		if json.Unmarshal([]byte(ae.Details["lines"]), &lines) == nil && len(lines) > 0 {
			return lines[0].VariantID, true
		}
		return "", true
	case apperror.BatchExpired:
		return "", true
	}
	return "", false
}

func (x *Orders) Release(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	allocs, err := x.allocations(ctx, tx, o)
	if err != nil || len(allocs) == 0 {
		return err
	}
	if err := x.e.Unreserve(ctx, tx, orderRef(o), allocs); err != nil {
		return err
	}
	return x.dropAllocations(ctx, tx, o)
}

func (x *Orders) Issue(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	allocs, err := x.allocations(ctx, tx, o)
	if err != nil {
		return err
	}
	if len(allocs) == 0 {
		return internal(ctx, "order holds no stock", errors.New(o.OrderNo))
	}
	// One line per reserved cell, so the sale takes exactly the batches it held.
	lines := make([]Line, len(allocs))
	for i, a := range allocs {
		lineID := o.Items[a.Line].ID
		lines[i] = Line{LineID: &lineID, VariantID: a.VariantID, WarehouseID: a.WarehouseID, BatchID: a.BatchID,
			Factor: decimal.NewFromInt(1), Qty: a.QtyBase}
	}
	posted, err := x.e.Issue(ctx, tx, orderRef(o), entity.MoveIssue, lines, allocs)
	if err != nil {
		return err
	}
	cogs := map[int]decimal.Decimal{}
	for i, p := range posted {
		cogs[allocs[i].Line] = cogs[allocs[i].Line].Add(p.Cost)
	}
	for line, c := range cogs {
		if err := x.e.repo.SetItemCogs(ctx, tx, o.Items[line].ID, c); err != nil {
			return internal(ctx, "failed to store cost of goods", err)
		}
		cost := c
		o.Items[line].CogsAmount = &cost
	}
	return x.dropAllocations(ctx, tx, o)
}

func (x *Orders) Restock(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	moves, err := x.e.repo.MovementsByReference(ctx, tx, entity.RefOrder, o.ID)
	if err != nil {
		return internal(ctx, "failed to read order movements", err)
	}
	var ids []string
	for _, m := range moves {
		if m.MovementType == entity.MoveIssue {
			ids = append(ids, m.ID)
		}
	}
	_, err = x.e.Reverse(ctx, tx, orderRef(o), ids)
	return err
}

// allocations reads what the order holds, with Line pointing into o.Items.
func (x *Orders) allocations(ctx context.Context, tx *gorm.DB, o *entity.Order) ([]Allocation, error) {
	rows, err := x.e.repo.Allocations(ctx, tx, o.ID)
	if err != nil {
		return nil, internal(ctx, "failed to read reservation", err)
	}
	index := map[string]int{}
	for i, it := range o.Items {
		index[it.ID] = i
	}
	out := make([]Allocation, 0, len(rows))
	for _, r := range rows {
		line, ok := index[r.OrderItemID]
		if !ok {
			continue
		}
		out = append(out, Allocation{Line: line, VariantID: r.VariantID, WarehouseID: r.WarehouseID, BatchID: r.BatchID, QtyBase: r.QtyBase})
	}
	return out, nil
}

func (x *Orders) dropAllocations(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	if err := x.e.repo.DeleteAllocations(ctx, tx, o.ID); err != nil {
		return internal(ctx, "failed to clear reservation", err)
	}
	return nil
}
