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

// CustomerInput is a customer as staff write them down.
type CustomerInput struct {
	Name          string
	Email         string
	Phone         string
	Address       string
	Notes         string
	CreditLimit   *decimal.Decimal
	CreditAllowed bool
}

// CustomerBalance is a customer with their debt to every branch.
type CustomerBalance struct {
	Customer
	Owed decimal.Decimal
}

// CustomerRow is a customer in the admin's list.
type CustomerRow struct {
	Customer
	// LastOrderAt is their last order or store sale.
	LastOrderAt *time.Time
	Owed        decimal.Decimal
	// Points of the current year, and the tier they give (nil without loyalty).
	Points int
	Tier   *LoyaltyTier
}

// CustomerStats sums a customer's paid orders that were not cancelled, and
// their store sales without what was returned.
type CustomerStats struct {
	Orders      int
	Spent       decimal.Decimal
	StoreSales  int
	StoreSpent  decimal.Decimal
	Owed        decimal.Decimal
	LastOrderAt *time.Time
}

// CustomerDetail is everything the admin sees of one customer.
type CustomerDetail struct {
	Customer  Customer
	Addresses []Address
	Stats     CustomerStats
	Loyalty   LoyaltyStatus
}
