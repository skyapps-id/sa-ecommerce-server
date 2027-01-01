package product

import (
	"cmp"
	"context"
	"math"
	"slices"

	"sa-ecommerce/server/internal/entity"
)

const (
	// relatedRow is one row of cards on a desktop.
	relatedRow = 5
	// relatedMax is two rows.
	relatedMax = 2 * relatedRow
)

// PublicRelated lists what a shopper looking at this product may also want.
func (u *Usecase) PublicRelated(ctx context.Context, id string) ([]entity.ProductSummary, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	p, err := u.GetPublic(ctx, id)
	if err != nil {
		return nil, err
	}
	found, err := u.products.FindRelated(ctx, id)
	if err != nil {
		return nil, internal(ctx, "failed to list related products", err)
	}
	price := p.Variants[0].SellingPrice()
	for _, v := range p.Variants[1:] {
		if v.SellingPrice().LessThan(price) {
			price = v.SellingPrice()
		}
	}
	return pickRelated(price.InexactFloat64(), found), nil
}

// pickRelated puts what can be bought first, then the nearest category, then
// the nearest price. Products from other categories only fill up the first row.
func pickRelated(price float64, found []entity.RelatedProduct) []entity.ProductSummary {
	// A ratio, so 50 against 100 thousand is as far as 5 against 10 million.
	gap := func(p entity.RelatedProduct) float64 {
		return math.Abs(math.Log(max(p.PriceMin.InexactFloat64(), 1) / max(price, 1)))
	}
	soldOut := func(p entity.RelatedProduct) int {
		if p.Available > 0 || p.ShopOnly {
			return 0
		}
		return 1
	}
	slices.SortFunc(found, func(a, b entity.RelatedProduct) int {
		return cmp.Or(
			cmp.Compare(soldOut(a), soldOut(b)),
			cmp.Compare(a.Distance, b.Distance),
			cmp.Compare(gap(a), gap(b)),
			cmp.Compare(b.ID, a.ID),
		)
	})
	near := 0
	for _, p := range found {
		if p.Distance < entity.RelatedElsewhere {
			near++
		}
	}
	filler := max(relatedRow-near, 0)
	out := make([]entity.ProductSummary, 0, relatedMax)
	for _, p := range found {
		if len(out) == relatedMax {
			break
		}
		if p.Distance >= entity.RelatedElsewhere {
			if filler == 0 {
				continue
			}
			filler--
		}
		out = append(out, p.ProductSummary)
	}
	return out
}
