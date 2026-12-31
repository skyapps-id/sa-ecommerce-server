package entity

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"
)

// Branch is a place orders ship from (RFC 0027). The web store is one: a
// branch has no catalog, prices or customers of its own.
type Branch struct {
	ID   string
	Code string
	Name string
	// City is what shoppers read under a product; empty shows the name.
	City  string
	Phone string
	// IsHQ marks the one branch that is always on.
	IsHQ     bool
	IsActive bool
	// Read only: where it ships from, and what it still needs before it can.
	Address         string
	Latitude        *float64
	Longitude       *float64
	OnlineWarehouse string
	CreatedAt       time.Time
}

// Place is what shoppers call the branch.
func (b *Branch) Place() string {
	if b.City != "" {
		return b.City
	}
	return b.Name
}

// Distance is how far the branch is from a point as the crow flies, in
// kilometres; a branch or address without a pin is farther than any other.
func (b *Branch) Distance(lat, lng *float64) float64 {
	if b.Latitude == nil || b.Longitude == nil || lat == nil || lng == nil {
		return math.Inf(1)
	}
	const rad, earth = math.Pi / 180, 6371
	dLat, dLng := (*lat-*b.Latitude)*rad, (*lng-*b.Longitude)*rad
	h := math.Pow(math.Sin(dLat/2), 2) + math.Cos(*b.Latitude*rad)*math.Cos(*lat*rad)*math.Pow(math.Sin(dLng/2), 2)
	return 2 * earth * math.Asin(math.Min(1, math.Sqrt(h)))
}

// BranchStock is a branch and what it can ship now, by variant.
type BranchStock struct {
	Branch
	Available map[string]int
}

// VariantBranch is a branch that has a variant to sell now.
type VariantBranch struct {
	ProductID string
	VariantID string
	BranchID  string
}

// NearestFirst sorts by the distance to a point, the head office first where
// that says nothing.
func NearestFirst(bs []BranchStock, lat, lng *float64) {
	slices.SortStableFunc(bs, func(a, b BranchStock) int {
		if a.IsHQ != b.IsHQ {
			if da, db := a.Distance(lat, lng), b.Distance(lat, lng); da == db {
				if a.IsHQ {
					return -1
				}
				return 1
			}
		}
		return cmp.Or(cmp.Compare(a.Distance(lat, lng), b.Distance(lat, lng)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
}

// BranchLines are the cart lines one branch ships.
type BranchLines struct {
	Branch Branch
	Lines  []CartLine
}

// SplitCart gives every line to a branch, in as few parcels as it can (RFC 0027
// §3): the first branch in bs that has them all, else the one with the most
// lines, again for what is left. A line is never split. serves may refuse a
// branch for its lines; nil allows all. ok is false when a line finds none.
func SplitCart(bs []BranchStock, lines []CartLine, serves func(*Branch, []CartLine) (bool, error)) (out []BranchLines, ok bool, err error) {
	left, bs := slices.Clone(lines), slices.Clone(bs)
	for len(left) > 0 {
		best, most := -1, []CartLine(nil)
		for i := range bs {
			var has []CartLine
			for _, l := range left {
				if bs[i].Available[l.Variant.ID] >= l.Item.Quantity {
					l.BranchID = bs[i].ID
					has = append(has, l)
				}
			}
			if len(has) > len(most) {
				best, most = i, has
			}
		}
		if best < 0 {
			return out, false, nil
		}
		b := bs[best].Branch
		bs = slices.Delete(bs, best, best+1)
		if serves != nil {
			yes, err := serves(&b, most)
			if err != nil {
				return nil, false, err
			}
			if !yes {
				continue
			}
		}
		out = append(out, BranchLines{Branch: b, Lines: most})
		left = slices.DeleteFunc(left, func(l CartLine) bool {
			return slices.ContainsFunc(most, func(m CartLine) bool { return m.Variant.ID == l.Variant.ID })
		})
	}
	return out, true, nil
}

// ShortCity drops what the government puts before a city's name.
func ShortCity(s string) string {
	for _, p := range []string{"Kota Administrasi ", "Kabupaten Administrasi ", "Kota ", "Kabupaten ", "Kab. "} {
		if rest, ok := strings.CutPrefix(s, p); ok {
			return rest
		}
	}
	return s
}

// BranchUse is what still ties a branch to its work.
type BranchUse struct {
	Stock  bool
	Orders bool
	Trips  bool
}
