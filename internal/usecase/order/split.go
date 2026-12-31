package order

import (
	"context"
	"slices"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
)

// split decides which branch ships what (RFC 0027 §3) and how each may bring
// it. A branch that cannot deliver to the address is passed over while another
// one can; the couriers are asked, so never call it in a transaction.
func (u *Usecase) split(ctx context.Context, customerID string, lines []entity.CartLine, addr *entity.Address) ([]usecase.QuoteGroup, error) {
	ids := make([]string, len(lines))
	for i := range lines {
		ids[i] = lines[i].Variant.ID
	}
	branches, err := u.Branches.Shippers(ctx, nil, ids)
	if err != nil {
		return nil, err
	}
	if len(branches) > 1 {
		lat, lng, err := u.near(ctx, customerID, addr)
		if err != nil {
			return nil, err
		}
		entity.NearestFirst(branches, lat, lng)
	}

	asked := map[string][]entity.ShippingRate{}
	options := func(b *entity.Branch, lines []entity.CartLine) ([]entity.ShippingRate, error) {
		key := b.ID
		for _, l := range lines {
			key += l.Variant.ID
		}
		if out, ok := asked[key]; ok {
			return out, nil
		}
		view := entity.CartView{Lines: lines}
		out, err := u.Shipping.Options(ctx, b.ID, location(addr), view.WeightGram(), view.Subtotal())
		if err == nil {
			asked[key] = out
		}
		return out, err
	}
	brings := func(b *entity.Branch, lines []entity.CartLine) (bool, error) {
		opts, err := options(b, lines)
		return slices.ContainsFunc(opts, func(r entity.ShippingRate) bool { return r.CourierCode != entity.CourierPickup }), err
	}
	any := func(b *entity.Branch, lines []entity.CartLine) (bool, error) {
		opts, err := options(b, lines)
		return len(opts) > 0, err
	}

	var parts []entity.BranchLines
	ok := false
	if len(branches) > 1 {
		if addr != nil {
			if parts, ok, err = entity.SplitCart(branches, lines, brings); err != nil {
				return nil, err
			}
		}
		if !ok {
			if parts, ok, err = entity.SplitCart(branches, lines, any); err != nil {
				return nil, err
			}
		}
	}
	if !ok {
		if parts, ok, err = entity.SplitCart(branches, lines, nil); err != nil {
			return nil, err
		}
	}
	if !ok {
		return nil, apperror.New(apperror.CartNotReady, "some items cannot be bought as they are; review the cart")
	}

	out := make([]usecase.QuoteGroup, len(parts))
	for i, p := range parts {
		view := entity.CartView{Lines: p.Lines}
		g := usecase.QuoteGroup{Branch: p.Branch, Lines: p.Lines, Subtotal: view.Subtotal(), WeightGram: view.WeightGram()}
		if g.Options, err = options(&p.Branch, p.Lines); err != nil {
			return nil, err
		}
		s, err := u.Shipping.Settings(ctx, p.Branch.ID)
		if err != nil {
			return nil, err
		}
		g.COD = s.StoreCourier.COD
		if s.Pickup.Enabled {
			g.Pickup = &s.Pickup
		}
		out[i] = g
	}
	return out, nil
}

// near is the point the shipping branch should be close to: where the order
// goes, else the shopper's main address; nil when neither is known.
func (u *Usecase) near(ctx context.Context, customerID string, addr *entity.Address) (lat, lng *float64, err error) {
	switch {
	case addr != nil:
		return addr.Latitude, addr.Longitude, nil
	case customerID != "":
		return u.Branches.HomeOf(ctx, customerID)
	}
	return nil, nil, nil
}

// choose picks each group's delivery: what the shopper chose, else the first
// courier, else pick-up.
func choose(groups []usecase.QuoteGroup, choices []usecase.ShipmentChoice) {
	for i := range groups {
		g := &groups[i]
		if g.Selected = chosen(g, choices); g.Selected != nil || len(g.Options) == 0 {
			continue
		}
		g.Selected = &g.Options[0]
		for k := range g.Options {
			if g.Options[k].CourierCode != entity.CourierPickup {
				g.Selected = &g.Options[k]
				break
			}
		}
	}
}

func chosen(g *usecase.QuoteGroup, choices []usecase.ShipmentChoice) *entity.ShippingRate {
	for _, c := range choices {
		if c.BranchID != g.Branch.ID {
			continue
		}
		for i := range g.Options {
			if g.Options[i].CourierCode == c.CourierCode && g.Options[i].ServiceCode == c.ServiceCode {
				return &g.Options[i]
			}
		}
	}
	return nil
}

// flat is every line of the groups, each knowing its branch.
func flat(groups []usecase.QuoteGroup) []entity.CartLine {
	var out []entity.CartLine
	for i := range groups {
		out = append(out, groups[i].Lines...)
	}
	return out
}

// branchesOf are the branches of the groups, sorted.
func branchesOf(groups []usecase.QuoteGroup) []string {
	out := make([]string, len(groups))
	for i := range groups {
		out[i] = groups[i].Branch.ID
	}
	slices.Sort(out)
	return out
}

// relock puts the lines read under the cart's lock in their groups; false when
// they are no longer the lines that were priced.
func relock(groups []usecase.QuoteGroup, locked []entity.CartLine) bool {
	n := 0
	for i := range groups {
		for k := range groups[i].Lines {
			old := &groups[i].Lines[k]
			at := slices.IndexFunc(locked, func(l entity.CartLine) bool { return l.Variant.ID == old.Variant.ID })
			if at < 0 || locked[at].Item.Quantity != old.Item.Quantity || !locked[at].UnitPrice().Equal(old.UnitPrice()) {
				return false
			}
			branch := old.BranchID
			*old = locked[at]
			old.BranchID = branch
			n++
		}
	}
	return n == len(locked)
}

// payable are the orders a payment covers: free ones wait for the others.
func payable(orders []*entity.Order) []*entity.Order {
	out := make([]*entity.Order, 0, len(orders))
	for _, o := range orders {
		if o.Total.IsPositive() {
			out = append(out, o)
		}
	}
	return out
}

// lead is the order that speaks for its checkout: one with something to pay.
func lead(orders []*entity.Order) *entity.Order {
	if p := payable(orders); len(p) > 0 {
		return p[0]
	}
	return orders[0]
}

func billOf(orders []*entity.Order) decimal.Decimal {
	sum := decimal.Zero
	for _, o := range orders {
		sum = sum.Add(o.Total)
	}
	return sum
}

// lockBill locks an order with the others of its checkout.
func (u *Usecase) lockBill(ctx context.Context, tx *gorm.DB, o *entity.Order) (cur *entity.Order, all []*entity.Order, err error) {
	if all, err = u.Orders.OfCheckout(ctx, tx, o.CheckoutID); err != nil {
		return nil, nil, err
	}
	for _, x := range all {
		if x.ID == o.ID {
			return x, all, nil
		}
	}
	return nil, nil, gorm.ErrRecordNotFound
}
