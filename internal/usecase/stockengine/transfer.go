package stockengine

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// TransferLine moves stock between warehouses with the same batch and cost.
type TransferLine struct {
	Line
	DestWarehouseID string
}

// Transfer posts transfer_out at the source and transfer_in at the
// destination in one go; FIFO layers move with their original cost and time.
func (e *Engine) Transfer(ctx context.Context, tx *gorm.DB, ref Ref, lines []TransferLine) ([]Posted, error) {
	src := make([]Line, len(lines))
	var dest []pair
	for i := range lines {
		if err := validLine(&lines[i].Line); err != nil {
			return nil, err
		}
		src[i] = lines[i].Line
		dest = append(dest, pair{lines[i].VariantID, lines[i].DestWarehouseID})
	}
	s, err := e.begin(ctx, tx, ref, src, dest...)
	if err != nil {
		return nil, err
	}
	out, details, err := s.issueAll(entity.MoveTransferOut, src)
	if err != nil {
		return nil, err
	}
	for i := range lines {
		for _, d := range details[i] {
			in := lines[i].Line
			in.WarehouseID = lines[i].DestWarehouseID
			in.BatchID = d.movement.BatchID
			if in.BatchID != nil {
				if err := e.repo.EnsureCell(ctx, tx, in.VariantID, in.WarehouseID, in.BatchID); err != nil {
					return nil, internal(ctx, "failed to create stock cell", err)
				}
				// A batch new to the destination: relock the pair (already
				// locked by begin, so this cannot block) to load its cell.
				if s.cell(in.VariantID, in.WarehouseID, in.BatchID) == nil {
					if err := s.lock(pair{in.VariantID, in.WarehouseID}); err != nil {
						return nil, err
					}
				}
			}
			qty := d.movement.QtyBase.Neg()
			if s.info[in.VariantID].CostMethod != entity.CostFIFO || len(d.layers) == 0 {
				m, err := s.receive(entity.MoveTransferIn, &in, qty, d.movement.UnitCost, s.ref.OccurredAt)
				if err != nil {
					return nil, err
				}
				out[i].Movements = append(out[i].Movements, *m)
				continue
			}
			// FIFO: one incoming movement per source layer keeps cost and age.
			left := qty
			for k, layer := range d.layers {
				m, err := s.receive(entity.MoveTransferIn, &in, d.layerQty[k], layer.UnitCost, layer.ReceivedAt)
				if err != nil {
					return nil, err
				}
				out[i].Movements = append(out[i].Movements, *m)
				left = left.Sub(d.layerQty[k])
			}
			if left.Sign() > 0 {
				m, err := s.receive(entity.MoveTransferIn, &in, left, d.movement.UnitCost, s.ref.OccurredAt)
				if err != nil {
					return nil, err
				}
				out[i].Movements = append(out[i].Movements, *m)
			}
		}
	}
	return out, nil
}
