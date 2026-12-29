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
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	Phone       *string    `json:"phone"`
	CreatedAt   time.Time  `json:"created_at"`
	LastOrderAt *time.Time `json:"last_order_at"`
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
			LastOrderAt: c.LastOrderAt, Points: c.Points, Tier: toTier(c.Tier)}
	}
	return out
}

type AdminCustomerResponse struct {
	CustomerResponse
	LastLoginAt *time.Time `json:"last_login_at"`
	// OrderCount and TotalSpent cover paid orders that were not cancelled.
	OrderCount  int                   `json:"order_count"`
	TotalSpent  string                `json:"total_spent"`
	LastOrderAt *time.Time            `json:"last_order_at"`
	Addresses   []AddressResponse     `json:"addresses"`
	Loyalty     LoyaltyStatusResponse `json:"loyalty"`
}

func ToAdminCustomerResponse(d *entity.CustomerDetail) AdminCustomerResponse {
	return AdminCustomerResponse{CustomerResponse: ToCustomerResponse(&d.Customer), LastLoginAt: d.Customer.LastLoginAt,
		OrderCount: d.Stats.Orders, TotalSpent: money.String(d.Stats.Spent), LastOrderAt: d.Stats.LastOrderAt,
		Addresses: ToAddressListResponse(d.Addresses).List, Loyalty: ToLoyaltyStatusResponse(&d.Loyalty)}
}
