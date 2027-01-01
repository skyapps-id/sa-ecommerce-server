package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
)

type LoyaltyTierBody struct {
	// ID is empty for a new tier; the server assigns it and it never changes.
	ID        string `json:"id" validate:"max=40"`
	Name      string `json:"name"`
	MinPoints int    `json:"min_points"`
}

func toTier(t *entity.LoyaltyTier) *LoyaltyTierBody {
	if t == nil {
		return nil
	}
	return &LoyaltyTierBody{ID: t.ID, Name: t.Name, MinPoints: t.MinPoints}
}

// LoyaltySettingsBody is both the request and the response.
type LoyaltySettingsBody struct {
	Enabled bool `json:"enabled"`
	// AmountPerPoint is how many rupiah of goods earn one point.
	AmountPerPoint string            `json:"amount_per_point" example:"10000"`
	Tiers          []LoyaltyTierBody `json:"tiers"`
}

func (b LoyaltySettingsBody) Entity() (entity.LoyaltySettings, error) {
	var p DecimalFields
	out := entity.LoyaltySettings{Enabled: b.Enabled, AmountPerPoint: p.Parse("amount_per_point", b.AmountPerPoint),
		Tiers: make([]entity.LoyaltyTier, len(b.Tiers))}
	for i, t := range b.Tiers {
		out.Tiers[i] = entity.LoyaltyTier{ID: t.ID, Name: t.Name, MinPoints: t.MinPoints}
	}
	return out, p.Err()
}

func ToLoyaltySettingsBody(s *entity.LoyaltySettings) LoyaltySettingsBody {
	out := LoyaltySettingsBody{Enabled: s.Enabled, AmountPerPoint: money.String(s.AmountPerPoint),
		Tiers: make([]LoyaltyTierBody, len(s.Tiers))}
	for i := range s.Tiers {
		out.Tiers[i] = *toTier(&s.Tiers[i])
	}
	return out
}

// LoyaltyStatusResponse is where a customer stands this year.
type LoyaltyStatusResponse struct {
	Enabled        bool   `json:"enabled"`
	AmountPerPoint string `json:"amount_per_point"`
	Year           int    `json:"year"`
	Points         int    `json:"points"`
	// ResetsOn is the day (WIB) points count from 0 again.
	ResetsOn string           `json:"resets_on" example:"2027-01-01"`
	Tier     *LoyaltyTierBody `json:"tier"`
	// NextTier is null at the highest tier.
	NextTier *LoyaltyTierBody `json:"next_tier"`
	// Tiers is the whole ladder, lowest first.
	Tiers []LoyaltyTierBody `json:"tiers"`
}

func ToLoyaltyStatusResponse(s *entity.LoyaltyStatus) LoyaltyStatusResponse {
	return LoyaltyStatusResponse{Enabled: s.Settings.Enabled, AmountPerPoint: money.String(s.Settings.AmountPerPoint),
		Year: s.Year, Points: s.Points, ResetsOn: s.ResetsOn().Format(time.DateOnly),
		Tier: toTier(s.Tier), NextTier: toTier(s.Next),
		Tiers: ToLoyaltySettingsBody(&s.Settings).Tiers}
}

type AdminCustomerRow struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Email is empty for some of those a store added.
	Email     string    `json:"email"`
	Phone     *string   `json:"phone"`
	CreatedAt time.Time `json:"created_at"`
	// LastOrderAt is their last order or store sale.
	LastOrderAt *time.Time `json:"last_order_at"`
	// HasAccount is false for one a store added who has not signed up online.
	HasAccount bool `json:"has_account"`
	// Owed to every branch, for store sales on credit.
	Owed string `json:"owed"`
	// Points of the current year.
	Points int `json:"points"`
	// Tier is null while loyalty is off.
	Tier *LoyaltyTierBody `json:"tier"`
}

type AdminCustomerListResponse struct {
	List       []AdminCustomerRow             `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToAdminCustomerListResponse(rows []entity.CustomerRow, page, limit int, more bool) AdminCustomerListResponse {
	out := AdminCustomerListResponse{List: make([]AdminCustomerRow, len(rows)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i := range rows {
		c := &rows[i]
		out.List[i] = AdminCustomerRow{ID: c.ID, Name: c.Name, Email: c.Email, Phone: c.Phone, CreatedAt: c.CreatedAt,
			LastOrderAt: c.LastOrderAt, HasAccount: c.HasPassword(), Owed: money.String(c.Owed), Points: c.Points, Tier: toTier(c.Tier)}
	}
	return out
}

type AdminCustomerResponse struct {
	CustomerResponse
	LastLoginAt *time.Time `json:"last_login_at"`
	// OrderCount and OnlineSpent cover paid orders that were not cancelled.
	OrderCount  int    `json:"order_count"`
	OnlineSpent string `json:"online_spent"`
	// StoreSales and StoreSpent are what they bought in the stores, without returns.
	StoreSales int    `json:"store_sales"`
	StoreSpent string `json:"store_spent"`
	// TotalSpent is both.
	TotalSpent  string     `json:"total_spent"`
	LastOrderAt *time.Time `json:"last_order_at"`
	Address     string     `json:"address"`
	Notes       string     `json:"notes"`
	// CreditLimit is the most they may owe; null is no limit.
	CreditLimit   *string               `json:"credit_limit"`
	CreditAllowed bool                  `json:"credit_allowed"`
	Owed          string                `json:"owed"`
	Addresses     []AddressResponse     `json:"addresses"`
	Loyalty       LoyaltyStatusResponse `json:"loyalty"`
}

func ToAdminCustomerResponse(d *entity.CustomerDetail) AdminCustomerResponse {
	return AdminCustomerResponse{CustomerResponse: ToCustomerResponse(&d.Customer), LastLoginAt: d.Customer.LastLoginAt,
		OrderCount: d.Stats.Orders, OnlineSpent: money.String(d.Stats.Spent), StoreSales: d.Stats.StoreSales,
		StoreSpent: money.String(d.Stats.StoreSpent), TotalSpent: money.String(d.Stats.Spent.Add(d.Stats.StoreSpent)), LastOrderAt: d.Stats.LastOrderAt,
		Address: d.Customer.Address, Notes: d.Customer.Notes, CreditLimit: money.StringPtr(d.Customer.CreditLimit),
		CreditAllowed: d.Customer.CreditAllowed, Owed: money.String(d.Stats.Owed),
		Addresses: ToAddressListResponse(d.Addresses).List, Loyalty: ToLoyaltyStatusResponse(&d.Loyalty)}
}

// CustomerRequest is a customer as staff write them down.
type CustomerRequest struct {
	Name  string `json:"name" validate:"required,max=100"`
	Email string `json:"email" validate:"max=254"`
	Phone string `json:"phone" validate:"max=30"`
	// Address and Notes are for the store; the customer does not see them.
	Address string `json:"address" validate:"max=300"`
	Notes   string `json:"notes" validate:"max=500"`
	// CreditLimit is the most they may owe; null is no limit. Setting one needs receivable.manage.
	CreditLimit *string `json:"credit_limit" example:"2000000"`
	// CreditAllowed: may buy on credit. Default true.
	CreditAllowed *bool `json:"credit_allowed"`
}

func (r CustomerRequest) ToEntity() (entity.CustomerInput, error) {
	var dec DecimalFields
	return entity.CustomerInput{Name: r.Name, Email: r.Email, Phone: r.Phone, Address: r.Address, Notes: r.Notes,
		CreditLimit: dec.Optional("credit_limit", r.CreditLimit), CreditAllowed: r.CreditAllowed == nil || *r.CreditAllowed}, dec.Err()
}

// PickCustomerResponse is a customer as the store sale form offers them.
type PickCustomerResponse struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Email         string  `json:"email"`
	Phone         string  `json:"phone"`
	CreditLimit   *string `json:"credit_limit"`
	CreditAllowed bool    `json:"credit_allowed"`
	// Owed is their debt to every branch.
	Owed string `json:"owed"`
}

func toPickCustomer(c *entity.CustomerBalance) PickCustomerResponse {
	out := PickCustomerResponse{ID: c.ID, Name: c.Name, Email: c.Email, CreditLimit: money.StringPtr(c.CreditLimit),
		CreditAllowed: c.CreditAllowed, Owed: money.String(c.Owed)}
	if c.Phone != nil {
		out.Phone = *c.Phone
	}
	return out
}

type PickCustomerListResponse struct {
	List       []PickCustomerResponse         `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToPickCustomerListResponse(rows []entity.CustomerBalance, page, limit int, more bool) PickCustomerListResponse {
	out := PickCustomerListResponse{List: make([]PickCustomerResponse, len(rows)), Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i := range rows {
		out.List[i] = toPickCustomer(&rows[i])
	}
	return out
}

// StoreCustomerResponse is a customer with what the store keeps about them.
type StoreCustomerResponse struct {
	PickCustomerResponse
	Address string `json:"address"`
	Notes   string `json:"notes"`
	// HasAccount: they signed up online, so name, email and phone are their own to change.
	HasAccount bool `json:"has_account"`
}

func ToStoreCustomerResponse(c *entity.CustomerBalance) StoreCustomerResponse {
	return StoreCustomerResponse{PickCustomerResponse: toPickCustomer(c), Address: c.Address, Notes: c.Notes, HasAccount: c.HasPassword()}
}
