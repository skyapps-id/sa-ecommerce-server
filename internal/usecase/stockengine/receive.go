package stockengine

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/utils"
)

// Receive posts incoming stock (purchase, positive adjustment).
func (e *Engine) Receive(ctx context.Context, tx *gorm.DB, ref Ref, t entity.MovementType, lines []Line) ([]Posted, error) {
	for i := range lines {
		if err := validLine(&lines[i]); err != nil {
			return nil, err
		}
	}
	s, err := e.begin(ctx, tx, ref, lines)
	if err != nil {
		return nil, err
	}
	out, err := s.receiveAll(t, lines)
	if err != nil {
		return nil, err
	}
	return out, s.flush()
}

func (s *session) receiveAll(t entity.MovementType, lines []Line) ([]Posted, error) {
	out := make([]Posted, len(lines))
	for i := range lines {
		l := &lines[i]
		if err := s.checkBatch(l); err != nil {
			return nil, err
		}
		cost, err := s.unitCostIn(l)
		if err != nil {
			return nil, err
		}
		m, err := s.receive(t, l, l.qtyBase(), cost, s.ref.OccurredAt)
		if err != nil {
			return nil, err
		}
		out[i] = Posted{Movements: []entity.Movement{*m}, Cost: m.TotalCost, UnitCost: m.UnitCost}
	}
	return out, nil
}

// receive adds stock to one cell at unitCost per base unit. receivedAt
// orders FIFO layers (transfers keep the original time).
func (s *session) receive(t entity.MovementType, l *Line, qtyBase, unitCost decimal.Decimal, receivedAt time.Time) (*entity.Movement, error) {
	c := s.cell(l.VariantID, l.WarehouseID, l.BatchID)
	if c == nil {
		return nil, s.missingCell(l)
	}
	before := c.OnHand
	if before.Sign() <= 0 {
		c.AvgCost = unitCost.Round(4)
	} else {
		c.AvgCost = before.Mul(c.AvgCost).Add(qtyBase.Mul(unitCost)).Div(before.Add(qtyBase)).Round(4)
	}
	c.OnHand = before.Add(qtyBase)
	m := s.movement(t, l, c, qtyBase, unitCost)
	if err := s.save(c, m); err != nil {
		return nil, err
	}
	if s.info[l.VariantID].CostMethod == entity.CostFIFO {
		layer := &entity.CostLayer{ID: utils.NewID(), VariantID: l.VariantID, WarehouseID: l.WarehouseID,
			BatchID: l.BatchID, ReceiptMovementID: m.ID, UnitCost: unitCost.Round(4), QtyRemaining: qtyBase,
			ReceivedAt: receivedAt}
		if err := s.repo.CreateLayer(s.ctx, s.tx, layer); err != nil {
			return nil, internal(s.ctx, "failed to write cost layer", err)
		}
	}
	return m, nil
}

// unitCostIn is the cost of incoming stock without a document cost: the
// cell's average, or COST_REQUIRED when the cell never had a cost.
func (s *session) unitCostIn(l *Line) (decimal.Decimal, error) {
	if l.UnitCost != nil {
		return *l.UnitCost, nil
	}
	c := s.cell(l.VariantID, l.WarehouseID, l.BatchID)
	if c != nil && c.AvgCost.Sign() > 0 {
		return c.AvgCost, nil
	}
	if l.ZeroCostIfUnknown {
		return decimal.Zero, nil
	}
	return decimal.Zero, apperror.New(apperror.CostRequired, "enter a cost price for this item").
		WithDetails(map[string]string{"sku": s.info[l.VariantID].SKU})
}

func (s *session) checkBatch(l *Line) error {
	if s.info[l.VariantID].LotTracked && l.BatchID == nil {
		return apperror.New(apperror.BatchRequired, "batch and expiry date are required").
			WithDetails(map[string]string{"sku": s.info[l.VariantID].SKU})
	}
	if !s.info[l.VariantID].LotTracked {
		l.BatchID = nil
	}
	return nil
}
