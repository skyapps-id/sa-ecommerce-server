package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Flash sale limits (RFC 0009).
const (
	MaxFlashSaleItems = 100
	// FlashSaleUpcomingWindow: the storefront shows the next session when it
	// starts within this long.
	FlashSaleUpcomingWindow = 24 * time.Hour
)

type FlashSaleStatus string

const (
	FlashSaleScheduled FlashSaleStatus = "scheduled"
	FlashSaleLive      FlashSaleStatus = "live"
	FlashSaleEnded     FlashSaleStatus = "ended"
	// FlashSaleInactive: switched off by the admin, whatever the schedule.
	FlashSaleInactive FlashSaleStatus = "inactive"
)

// FlashSale is a scheduled session: its items sell at the flash price while
// now is inside [StartsAt, EndsAt) and their quota lasts.
type FlashSale struct {
	ID        string
	Title     string
	StartsAt  time.Time
	EndsAt    time.Time
	IsActive  bool
	Items     []FlashSaleItem
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (s FlashSale) Status(now time.Time) FlashSaleStatus {
	switch {
	case !s.IsActive:
		return FlashSaleInactive
	case now.Before(s.StartsAt):
		return FlashSaleScheduled
	case now.Before(s.EndsAt):
		return FlashSaleLive
	}
	return FlashSaleEnded
}

// Started is true once the session's start has passed: prices and sold items
// are locked from then on (RFC 0009 §1).
func (s FlashSale) Started(now time.Time) bool { return !now.Before(s.StartsAt) }

func (s FlashSale) Sold() int {
	n := 0
	for _, it := range s.Items {
		n += it.Sold
	}
	return n
}

// Overlaps is whether two sessions share any moment.
func (s FlashSale) Overlaps(o FlashSale) bool {
	return s.StartsAt.Before(o.EndsAt) && o.StartsAt.Before(s.EndsAt)
}

type FlashSaleItem struct {
	ID          string
	FlashSaleID string
	VariantID   string
	FlashPrice  decimal.Decimal
	Quota       int
	Sold        int
	// PerCustomerLimit nil means no limit; with one, only signed-in shoppers
	// get the flash price (RFC 0009 decision 2).
	PerCustomerLimit *int
	SortOrder        int
	// Variant is read with the item for display; Product carries name, slug,
	// option names and translations only.
	Variant        ProductVariant
	Product        Product
	CategoryActive bool
	ImageURL       *string
}

// Buyable is whether the storefront may sell the item at all, stock aside.
func (it FlashSaleItem) Buyable() bool {
	return it.Product.Status == ProductActive && !it.Product.ShopOnly && it.Variant.IsActive && it.CategoryActive
}

func (it FlashSaleItem) Remaining() int { return max(it.Quota-it.Sold, 0) }

// SoldPercent is what the storefront shows instead of exact numbers.
func (it FlashSaleItem) SoldPercent() int { return soldPercent(it.Sold, it.Quota) }

func soldPercent(sold, quota int) int {
	if quota <= 0 {
		return 100
	}
	return min(sold*100/quota, 100)
}

// FlashOffer is a variant's live flash price, read with the variant: the
// session is live and quota is left.
type FlashOffer struct {
	ItemID           string
	Price            decimal.Decimal
	EndsAt           time.Time
	Quota            int
	Sold             int
	PerCustomerLimit *int
	// Bought is what this shopper already holds under the offer, in orders
	// that are not expired or cancelled; 0 for a guest.
	Bought int
}

func (f FlashOffer) Remaining() int { return max(f.Quota-f.Sold, 0) }

func (f FlashOffer) SoldPercent() int { return soldPercent(f.Sold, f.Quota) }

// Allowance is how many more this shopper may buy at the flash price.
func (f FlashOffer) Allowance() int {
	n := f.Remaining()
	if f.PerCustomerLimit != nil {
		n = min(n, *f.PerCustomerLimit-f.Bought)
	}
	return max(n, 0)
}

// ShownCompareAt is the struck-through price next to a flash price: the
// higher of the variant's compare-at price and its normal price.
func ShownCompareAt(v ProductVariant) *decimal.Decimal {
	if v.Flash == nil {
		return v.CompareAtPrice
	}
	p := v.Price
	if v.CompareAtPrice != nil && v.CompareAtPrice.GreaterThan(p) {
		p = *v.CompareAtPrice
	}
	return &p
}

// FlashVariant is a variant an admin may put in a session: search results
// for the session form.
type FlashVariant struct {
	Variant  ProductVariant
	Product  Product
	ImageURL *string
}
