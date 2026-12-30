package model

import "sa-ecommerce/server/internal/entity"

// RatingRow is a product_rating_totals row; every column is NULL when the
// product has none.
type RatingRow struct {
	Star1, Star2, Star3, Star4, Star5 *int
}

// ToEntity is nil without visible reviews.
func (r RatingRow) ToEntity() *entity.RatingSummary {
	var out entity.RatingSummary
	for i, n := range []*int{r.Star1, r.Star2, r.Star3, r.Star4, r.Star5} {
		if n != nil {
			out.Stars[i] = *n
		}
	}
	if out.Count() == 0 {
		return nil
	}
	return &out
}
