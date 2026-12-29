package product

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
)

// OpeningStock posts the starting stock of new variants (RFC 0010 §11),
// inside the product save.
type OpeningStock interface {
	PostOpening(ctx context.Context, tx *gorm.DB, actor string, lines []entity.StockLineInput) error
}

const maxUnits = 5

var (
	maxMinStock = decimal.NewFromInt(maxStock)
	maxFactor   = decimal.NewFromInt(100_000)
	maxCost     = decimal.NewFromInt(1_000_000_000)
)

// normalizeStock checks the stock settings (RFC 0010 §1, §5, §6).
func normalizeStock(p *entity.Product) error {
	if p.CostMethod == "" {
		p.CostMethod = entity.CostAverage
	}
	if !p.CostMethod.Valid() {
		return invalid("cost_method", "average or fifo")
	}
	if m := p.MinStockQty; m != nil && (m.IsNegative() || m.GreaterThan(maxMinStock) || !m.Equal(m.Truncate(3))) {
		return invalid("min_stock_qty", "between 0 and 1000000")
	}
	for i := range p.Variants {
		v := &p.Variants[i]
		field := func(name string) string { return fmt.Sprintf("variants[%d].%s", i, name) }
		if v.UnitID != "" && !validID(v.UnitID) {
			return invalid(field("unit_id"), "unknown unit")
		}
		if len(v.Units) > maxUnits {
			return invalid(field("units"), fmt.Sprintf("at most %d units", maxUnits))
		}
		seen := map[string]bool{}
		for j, x := range v.Units {
			uf := fmt.Sprintf("variants[%d].units[%d]", i, j)
			if !validID(x.UnitID) || seen[x.UnitID] || x.UnitID == v.UnitID {
				return invalid(uf+".unit_id", "a unit other than the base unit, once")
			}
			seen[x.UnitID] = true
			if !x.Factor.GreaterThan(decimal.NewFromInt(1)) || x.Factor.GreaterThan(maxFactor) || !x.Factor.Equal(x.Factor.Truncate(6)) {
				return invalid(uf+".factor", "more than 1 base unit, at most 100000")
			}
		}
		if v.InitialStock > 0 && p.IsLotTracked {
			return invalid(field("initial_stock"), "a lot-tracked product starts its stock with a batch in Penyesuaian")
		}
		if c := v.InitialCost; c != nil && (c.IsNegative() || c.GreaterThan(maxCost)) {
			return invalid(field("initial_cost"), "between 0 and 1000000000")
		}
	}
	return nil
}

func errLocked(field string) error {
	return apperror.New(apperror.CostMethodLocked, "the product already has stock movements").
		WithDetails(map[string]string{field: "locked"})
}

// checkLocked refuses changes that would rewrite past stock: the cost method,
// lot tracking and a variant's base unit lock once stock has moved.
func checkLocked(in, cur *entity.Product) error {
	if !cur.HasMovements {
		return nil
	}
	if in.CostMethod != cur.CostMethod {
		return errLocked("cost_method")
	}
	if in.IsLotTracked != cur.IsLotTracked {
		return errLocked("is_lot_tracked")
	}
	for i, v := range in.Variants {
		for _, e := range cur.Variants {
			if e.ID == v.ID && v.UnitID != e.UnitID {
				return errLocked(fmt.Sprintf("variants[%d].unit_id", i))
			}
		}
	}
	return nil
}
