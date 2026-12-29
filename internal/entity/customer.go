package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// CustomerFilter narrows the admin's customer list.
type CustomerFilter struct {
	// Query matches the name, email or phone.
	Query string
	// Tiers keeps customers in any of these loyalty tiers; empty keeps all.
	Tiers []string
	Page  int
	Limit int
}

// CustomerRow is a customer in the admin's list.
type CustomerRow struct {
	Customer
	LastOrderAt *time.Time
	// Points of the current year, and the tier they give (nil without loyalty).
	Points int
	Tier   *LoyaltyTier
}

// CustomerStats sums a customer's paid orders that were not cancelled.
type CustomerStats struct {
	Orders      int
	Spent       decimal.Decimal
	LastOrderAt *time.Time
}

// CustomerDetail is everything the admin sees of one customer.
type CustomerDetail struct {
	Customer  Customer
	Addresses []Address
	Stats     CustomerStats
	Loyalty   LoyaltyStatus
}
