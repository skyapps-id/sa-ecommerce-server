package stockengine

import (
	"context"
	"fmt"
	"sort"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// Reverse cancels movements with opposite ones at their original cost (a paid
// order cancelled with restock). Issued stock goes back to the batch and the
// FIFO layers it came from; reversed receipts leave their own layer first.
func (e *Engine) Reverse(ctx context.Context, tx *gorm.DB, ref Ref, movementIDs []string) ([]entity.Movement, error) {
	if len(movementIDs) == 0 {
		return nil, nil
	}
	moves, err := e.repo.MovementsByIDs(ctx, tx, movementIDs)
	if err != nil {
		return nil, internal(ctx, "failed to read movements", err)
	}
	lines := make([]Line, len(moves))
	for i, m := range moves {
		lines[i] = Line{VariantID: m.VariantID, WarehouseID: m.WarehouseID, BatchID: m.BatchID, UnitID: m.UnitID,
			Factor: m.Factor, Qty: m.Qty.Abs()}
	}
	s, err := e.begin(ctx, tx, ref, lines)
	if err != nil {
		return nil, err
	}
	out := make([]entity.Movement, 0, len(moves))
	for i := range moves {
		orig := moves[i]
		l := &lines[i]
		l.LineID = orig.ReferenceLineID
		c := s.cell(orig.VariantID, orig.WarehouseID, orig.BatchID)
		if c == nil {
			return nil, internal(ctx, "stock cell missing", fmt.Errorf("movement %s", orig.ID))
		}
		var m *entity.Movement
		if orig.QtyBase.Sign() < 0 {
			m, err = s.reverseIssue(c, l, orig)
		} else {
			m, err = s.reverseReceipt(c, l, orig)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, s.flush()
}

// reverseIssue brings issued stock back and restores the layers it was taken from.
func (s *session) reverseIssue(c *entity.Balance, l *Line, orig entity.Movement) (*entity.Movement, error) {
	qty := orig.QtyBase.Abs()
	before := c.OnHand
	if before.Sign() <= 0 {
		c.AvgCost = orig.UnitCost
	} else {
		c.AvgCost = before.Mul(c.AvgCost).Add(qty.Mul(orig.UnitCost)).Div(before.Add(qty)).Round(4)
	}
	c.OnHand = before.Add(qty)
	m := s.movement(entity.MoveReversal, l, c, qty, orig.UnitCost)
	m.ReversalOfID = &orig.ID
	if err := s.save(c, m); err != nil {
		return nil, err
	}
	used, err := s.repo.Consumptions(s.ctx, s.tx, orig.ID)
	if err != nil {
		return nil, internal(s.ctx, "failed to read layer consumptions", err)
	}
	if len(used) == 0 {
		return m, nil
	}
	ids := make([]string, len(used))
	for k, u := range used {
		ids[k] = u.LayerID
	}
	layers, err := s.repo.LockLayers(s.ctx, s.tx, ids)
	if err != nil {
		return nil, internal(s.ctx, "failed to lock cost layers", err)
	}
	byID := map[string]entity.CostLayer{}
	for _, layer := range layers {
		byID[layer.ID] = layer
	}
	for _, u := range used {
		if err := s.repo.SetLayerQty(s.ctx, s.tx, u.LayerID, byID[u.LayerID].QtyRemaining.Add(u.Qty)); err != nil {
			return nil, internal(s.ctx, "failed to restore cost layer", err)
		}
	}
	return m, nil
}

// reverseReceipt takes a receipt back out at its own cost.
func (s *session) reverseReceipt(c *entity.Balance, l *Line, orig entity.Movement) (*entity.Movement, error) {
	qty := orig.QtyBase.Abs()
	if c.Available().LessThan(qty) {
		return nil, insufficient([]Shortage{s.short(orig.VariantID, qty, c.Available())})
	}
	if rest := c.OnHand.Sub(qty); rest.Sign() > 0 {
		c.AvgCost = c.OnHand.Mul(c.AvgCost).Sub(qty.Mul(orig.UnitCost)).Div(rest).Round(4)
		if c.AvgCost.Sign() < 0 {
			c.AvgCost = decimal.Zero
		}
	}
	c.OnHand = c.OnHand.Sub(qty)
	m := s.movement(entity.MoveReversal, l, c, qty.Neg(), orig.UnitCost)
	m.ReversalOfID = &orig.ID
	if err := s.save(c, m); err != nil {
		return nil, err
	}
	if s.info[orig.VariantID].CostMethod == entity.CostFIFO {
		if err := s.takeFromLayers(c, orig, qty, m.ID); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// takeFromLayers removes a reversed receipt from FIFO: its own layer first,
// then the oldest other layers.
func (s *session) takeFromLayers(c *entity.Balance, orig entity.Movement, qty decimal.Decimal, movementID string) error {
	layers, err := s.repo.LockOpenLayers(s.ctx, s.tx, orig.VariantID, orig.WarehouseID, c.BatchID)
	if err != nil {
		return internal(s.ctx, "failed to lock cost layers", err)
	}
	sort.SliceStable(layers, func(i, j int) bool {
		return layers[i].ReceiptMovementID == orig.ID && layers[j].ReceiptMovementID != orig.ID
	})
	left := qty
	for _, layer := range layers {
		if left.Sign() <= 0 {
			break
		}
		take := decimal.Min(left, layer.QtyRemaining)
		if err := s.repo.SetLayerQty(s.ctx, s.tx, layer.ID, layer.QtyRemaining.Sub(take)); err != nil {
			return internal(s.ctx, "failed to update cost layer", err)
		}
		if err := s.repo.CreateConsumption(s.ctx, s.tx, &entity.LayerConsumption{MovementID: movementID,
			LayerID: layer.ID, Qty: take, UnitCost: layer.UnitCost}); err != nil {
			return internal(s.ctx, "failed to write layer consumption", err)
		}
		left = left.Sub(take)
	}
	return nil
}
