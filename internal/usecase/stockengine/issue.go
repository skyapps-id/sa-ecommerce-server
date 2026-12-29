package stockengine

import (
	"context"
	"sort"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
)

// Issue posts outgoing stock (paid order, negative adjustment). release is
// stock the lines held (an order's reservation), given back under the same
// locks before issuing so all cells are locked in one fixed order.
func (e *Engine) Issue(ctx context.Context, tx *gorm.DB, ref Ref, t entity.MovementType, lines []Line, release []Allocation) ([]Posted, error) {
	for i := range lines {
		if err := validLine(&lines[i]); err != nil {
			return nil, err
		}
	}
	s, err := e.begin(ctx, tx, ref, lines, pairsOf(release)...)
	if err != nil {
		return nil, err
	}
	if err := s.unreserve(release); err != nil {
		return nil, err
	}
	out, _, err := s.issueAll(t, lines)
	return out, err
}

// issued keeps what an outgoing movement used, for transfers.
type issued struct {
	movement entity.Movement
	layers   []entity.CostLayer
	layerQty []decimal.Decimal
}

// issueAll checks every line first (one INSUFFICIENT_STOCK listing all of
// them), then posts.
func (s *session) issueAll(t entity.MovementType, lines []Line) ([]Posted, [][]issued, error) {
	type plan struct {
		cells []*entity.Balance
		qtys  []decimal.Decimal
	}
	plans := make([]plan, len(lines))
	var short []Shortage
	// Lines of the same cell share its stock: count them in memory while planning.
	planned := map[*entity.Balance]decimal.Decimal{}
	for i := range lines {
		l := &lines[i]
		if !s.info[l.VariantID].LotTracked {
			l.BatchID = nil
		}
		cells, qtys, sh, err := s.pick(l, l.qtyBase())
		if err != nil {
			return nil, nil, err
		}
		if sh != nil {
			short = append(short, *sh)
			continue
		}
		for j, c := range cells {
			planned[c] = planned[c].Add(qtys[j])
			if planned[c].GreaterThan(c.Available()) {
				short = append(short, s.short(l.VariantID, planned[c], c.Available()))
			}
		}
		plans[i] = plan{cells, qtys}
	}
	if len(short) > 0 {
		return nil, nil, insufficient(short)
	}
	out := make([]Posted, len(lines))
	details := make([][]issued, len(lines))
	for i := range lines {
		l := &lines[i]
		total := decimal.Zero
		var moves []entity.Movement
		for j, c := range plans[i].cells {
			m, layers, layerQty, err := s.issueCell(t, l, c, plans[i].qtys[j])
			if err != nil {
				return nil, nil, err
			}
			moves = append(moves, *m)
			total = total.Add(m.QtyBase.Neg().Mul(m.UnitCost))
			details[i] = append(details[i], issued{movement: *m, layers: layers, layerQty: layerQty})
		}
		qb := l.qtyBase()
		unit := decimal.Zero
		if qb.Sign() > 0 {
			unit = total.Div(qb).Round(4)
		}
		out[i] = Posted{Movements: moves, Cost: total.Round(costDecimals), UnitCost: unit}
	}
	return out, details, nil
}

// issueCell takes qtyBase out of one cell; FIFO consumes layers oldest first
// and values anything the layers do not cover at the cell's average.
func (s *session) issueCell(t entity.MovementType, l *Line, c *entity.Balance, qtyBase decimal.Decimal) (*entity.Movement, []entity.CostLayer, []decimal.Decimal, error) {
	cost := c.AvgCost
	var used []entity.CostLayer
	var usedQty []decimal.Decimal
	if s.info[l.VariantID].CostMethod == entity.CostFIFO {
		layers, err := s.repo.LockOpenLayers(s.ctx, s.tx, l.VariantID, l.WarehouseID, c.BatchID)
		if err != nil {
			return nil, nil, nil, internal(s.ctx, "failed to lock cost layers", err)
		}
		left := qtyBase
		total := decimal.Zero
		for _, layer := range layers {
			if left.Sign() <= 0 {
				break
			}
			take := decimal.Min(left, layer.QtyRemaining)
			used = append(used, layer)
			usedQty = append(usedQty, take)
			total = total.Add(take.Mul(layer.UnitCost))
			left = left.Sub(take)
		}
		total = total.Add(left.Mul(c.AvgCost))
		cost = total.Div(qtyBase)
	}
	c.OnHand = c.OnHand.Sub(qtyBase)
	m := s.movement(t, l, c, qtyBase.Neg(), cost)
	if err := s.save(c, m); err != nil {
		return nil, nil, nil, err
	}
	for i, layer := range used {
		if err := s.repo.SetLayerQty(s.ctx, s.tx, layer.ID, layer.QtyRemaining.Sub(usedQty[i])); err != nil {
			return nil, nil, nil, internal(s.ctx, "failed to update cost layer", err)
		}
		if err := s.repo.CreateConsumption(s.ctx, s.tx, &entity.LayerConsumption{MovementID: m.ID, LayerID: layer.ID,
			Qty: usedQty[i], UnitCost: layer.UnitCost}); err != nil {
			return nil, nil, nil, internal(s.ctx, "failed to write layer consumption", err)
		}
	}
	return m, used, usedQty, nil
}

// pick chooses the cells a line takes from: the named batch, the batch-less
// cell, or FEFO over unexpired batches.
func (s *session) pick(l *Line, qtyBase decimal.Decimal) ([]*entity.Balance, []decimal.Decimal, *Shortage, error) {
	info := s.info[l.VariantID]
	if !info.LotTracked || l.BatchID != nil {
		c := s.cell(l.VariantID, l.WarehouseID, l.BatchID)
		if c == nil {
			sh := s.short(l.VariantID, qtyBase, decimal.Zero)
			return nil, nil, &sh, nil
		}
		if c.Available().LessThan(qtyBase) {
			sh := s.short(l.VariantID, qtyBase, c.Available())
			return nil, nil, &sh, nil
		}
		return []*entity.Balance{c}, []decimal.Decimal{qtyBase}, nil, nil
	}
	var candidates []*entity.Balance
	expiredStock := false
	for _, c := range s.cells[pair{l.VariantID, l.WarehouseID}] {
		if c.Batch == nil || c.Available().Sign() <= 0 {
			continue
		}
		if c.Batch.Expired(s.ref.BusinessDate) {
			expiredStock = true
			continue
		}
		candidates = append(candidates, c)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i].Batch, candidates[j].Batch
		if !a.ExpiryDate.Equal(b.ExpiryDate) {
			return a.ExpiryDate.Before(b.ExpiryDate)
		}
		return a.BatchCode < b.BatchCode
	})
	var cells []*entity.Balance
	var qtys []decimal.Decimal
	left := qtyBase
	total := decimal.Zero
	for _, c := range candidates {
		if left.Sign() <= 0 {
			break
		}
		take := decimal.Min(left, c.Available())
		cells = append(cells, c)
		qtys = append(qtys, take)
		left = left.Sub(take)
		total = total.Add(c.Available())
	}
	if left.Sign() > 0 {
		if expiredStock && total.Sign() == 0 {
			return nil, nil, nil, apperror.New(apperror.BatchExpired, "only expired batches are left").
				WithDetails(map[string]string{"sku": info.SKU})
		}
		sh := s.short(l.VariantID, qtyBase, total)
		return nil, nil, &sh, nil
	}
	return cells, qtys, nil, nil
}
