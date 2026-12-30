package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// LoyaltySettings is how shoppers earn points and which tier the points of a
// year give (RFC 0015). It is one JSON document in store_settings.
type LoyaltySettings struct {
	Enabled bool `json:"enabled"`
	// AmountPerPoint is how many rupiah of goods earn one point.
	AmountPerPoint decimal.Decimal `json:"amount_per_point"`
	// Tiers are sorted by MinPoints; the first starts at 0.
	Tiers []LoyaltyTier `json:"tiers"`
}

// SettingLoyalty is where they are stored.
const SettingLoyalty = "loyalty"

// LoyaltyTier is a customer group. ID never changes, so a voucher can name the
// tier it is for even after the tier is renamed.
type LoyaltyTier struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MinPoints int    `json:"min_points"`
}

// DefaultLoyaltySettings applies until the admin saves their own.
func DefaultLoyaltySettings() LoyaltySettings {
	return LoyaltySettings{
		Enabled:        true,
		AmountPerPoint: decimal.NewFromInt(10000),
		Tiers: []LoyaltyTier{
			{ID: "bronze", Name: "Bronze", MinPoints: 0},
			{ID: "silver", Name: "Silver", MinPoints: 100},
			{ID: "gold", Name: "Gold", MinPoints: 500},
			{ID: "platinum", Name: "Platinum", MinPoints: 1000},
		},
	}
}

// PointsFor is what an order earns: its goods after discount, without
// shipping, rounded down.
func (s *LoyaltySettings) PointsFor(o *Order) int {
	if !s.Enabled || !s.AmountPerPoint.IsPositive() {
		return 0
	}
	n := o.Subtotal.Sub(o.Discount).Div(s.AmountPerPoint).Floor().IntPart()
	return int(max(n, 0))
}

// TierFor returns the tier points reach and the one after it; either may be nil.
func (s *LoyaltySettings) TierFor(points int) (tier, next *LoyaltyTier) {
	for i := range s.Tiers {
		if s.Tiers[i].MinPoints > points {
			return tier, &s.Tiers[i]
		}
		tier = &s.Tiers[i]
	}
	return tier, nil
}

// PointRange is Min to Max points, Max exclusive; nil has no upper end.
type PointRange struct {
	Min int
	Max *int
}

// RangeOf is the points that give tier id; ok is false for an unknown tier.
func (s *LoyaltySettings) RangeOf(id string) (r PointRange, ok bool) {
	for i, t := range s.Tiers {
		if t.ID != id {
			continue
		}
		r.Min = t.MinPoints
		if i+1 < len(s.Tiers) {
			r.Max = &s.Tiers[i+1].MinPoints
		}
		return r, true
	}
	return r, false
}

// PointEntry is what one completed order earned.
type PointEntry struct {
	CustomerID string
	OrderID    string
	Year       int
	Points     int
}

// LoyaltyStatus is where one customer stands this year.
type LoyaltyStatus struct {
	Settings LoyaltySettings
	Year     int
	Points   int
	Tier     *LoyaltyTier
	Next     *LoyaltyTier
}

// ResetsOn is the first day the points count from 0 again.
func (s *LoyaltyStatus) ResetsOn() time.Time {
	return time.Date(s.Year+1, time.January, 1, 0, 0, 0, 0, time.UTC)
}
