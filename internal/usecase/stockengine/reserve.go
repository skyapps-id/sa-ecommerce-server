package stockengine

import (
	"context"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Reserve holds stock for an order: batches are picked FEFO now and returned
// so the order can release or issue exactly what it held.
func (e *Engine) Reserve(ctx context.Context, tx *gorm.DB, ref Ref, lines []Line) ([]Allocation, error) {
	for i := range lines {
		if err := validLine(&lines[i]); err != nil {
			return nil, err
		}
	}
	s, err := e.begin(ctx, tx, ref, lines)
	if err != nil {
		return nil, err
	}
	var out []Allocation
	var short []Shortage
	for i := range lines {
		l := &lines[i]
		if !s.info[l.VariantID].LotTracked {
			l.BatchID = nil
		}
		cells, qtys, sh, err := s.pick(l, l.qtyBase())
		if err != nil {
			return nil, err
		}
		if sh != nil {
			short = append(short, *sh)
			continue
		}
		for j, c := range cells {
			// Hold in memory first, so a later line of the same cell sees it.
			c.Reserved = c.Reserved.Add(qtys[j])
			out = append(out, Allocation{Line: i, VariantID: l.VariantID, WarehouseID: l.WarehouseID, BatchID: c.BatchID, QtyBase: qtys[j]})
		}
	}
	if len(short) > 0 {
		return nil, insufficient(short)
	}
	for _, cells := range s.cells {
		for _, c := range cells {
			if err := e.repo.SaveCell(ctx, tx, c, ref.OccurredAt); err != nil {
				return nil, internal(ctx, "failed to save reservation", err)
			}
		}
	}
	return out, nil
}

// Unreserve releases reserved stock (order cancelled or expired unpaid).
func (e *Engine) Unreserve(ctx context.Context, tx *gorm.DB, ref Ref, allocations []Allocation) error {
	if len(allocations) == 0 {
		return nil
	}
	s, err := e.begin(ctx, tx, ref, nil, pairsOf(allocations)...)
	if err != nil {
		return err
	}
	return s.unreserve(allocations)
}

// unreserve gives back what allocations held; their cells are locked already.
func (s *session) unreserve(allocations []Allocation) error {
	for _, a := range allocations {
		c := s.cell(a.VariantID, a.WarehouseID, a.BatchID)
		if c == nil {
			continue
		}
		c.Reserved = decimal.Max(decimal.Zero, c.Reserved.Sub(a.QtyBase))
		if err := s.repo.SaveCell(s.ctx, s.tx, c, s.ref.OccurredAt); err != nil {
			return internal(s.ctx, "failed to release reservation", err)
		}
	}
	return nil
}

func pairsOf(allocations []Allocation) []pair {
	out := make([]pair, len(allocations))
	for i, a := range allocations {
		out[i] = pair{a.VariantID, a.WarehouseID}
	}
	return out
}
