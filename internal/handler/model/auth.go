package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
)

// LoginRequest does not check the email format: a malformed email simply
// matches no account.
type LoginRequest struct {
	Email    string `json:"email" validate:"required,max=254"`
	Password string `json:"password" validate:"required,max=200"`
}

type RegisterRequest struct {
	Name     string  `json:"name" validate:"required,max=100"`
	Email    string  `json:"email" validate:"required,email,max=254"`
	Password string  `json:"password" validate:"required,min=8,max=72"`
	Phone    *string `json:"phone" validate:"omitempty,max=20"`
}

type ForgotPasswordRequest struct {
	Email string `json:"email" validate:"required,email,max=254"`
}

type ResetPasswordRequest struct {
	Token    string `json:"token" validate:"required,max=200"`
	Password string `json:"password" validate:"required,min=8,max=72"`
}

type VerifyEmailRequest struct {
	Token string `json:"token" validate:"required,max=200"`
}

type AdminResponse struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	LastLoginAt *time.Time `json:"last_login_at"`
	// Role is null for a user who was never given one: they may do nothing.
	Role *UserRoleResponse `json:"role"`
	// Permissions are all the role gives; the server checks them on every call.
	Permissions []string `json:"permissions"`
	// AllBranches also opens what belongs to the company: products, promotions,
	// settings and accounting. GET /v1/admin/branches lists the branches reached.
	AllBranches bool     `json:"all_branches"`
	BranchIDs   []string `json:"branch_ids"`
}

func ToAdminResponse(a *entity.Admin) AdminResponse {
	out := AdminResponse{ID: a.ID, Email: a.Email, Name: a.Name, LastLoginAt: a.LastLoginAt, Role: toUserRole(a.Role), Permissions: []string{},
		AllBranches: a.AllBranches, BranchIDs: append([]string{}, a.BranchIDs...)}
	if a.Role != nil {
		out.Permissions = append(out.Permissions, a.Role.Allowed()...)
	}
	return out
}

type CustomerResponse struct {
	ID            string  `json:"id"`
	Email         string  `json:"email"`
	Name          string  `json:"name"`
	Phone         *string `json:"phone"`
	AvatarURL     *string `json:"avatar_url"`
	EmailVerified bool    `json:"email_verified"`
	// HasPassword is false for accounts that only sign in with Google; they
	// set a password without confirming the current one.
	HasPassword bool      `json:"has_password"`
	CreatedAt   time.Time `json:"created_at"`
}

func ToCustomerResponse(c *entity.Customer) CustomerResponse {
	return CustomerResponse{ID: c.ID, Email: c.Email, Name: c.Name, Phone: c.Phone,
		AvatarURL: c.AvatarURL, EmailVerified: c.EmailVerifiedAt != nil,
		HasPassword: c.HasPassword(), CreatedAt: c.CreatedAt}
}

// CustomerSessionResponse hands the token to the front server, which keeps it
// in its own httpOnly cookie and sends it back as a bearer token.
type CustomerSessionResponse struct {
	Token     string           `json:"token"`
	ExpiresAt time.Time        `json:"expires_at"`
	Customer  CustomerResponse `json:"customer"`
}

func ToCustomerSessionResponse(c *entity.Customer, t *entity.SessionToken) CustomerSessionResponse {
	return CustomerSessionResponse{Token: t.Token, ExpiresAt: t.ExpiresAt, Customer: ToCustomerResponse(c)}
}

type ProfileRequest struct {
	Name string `json:"name" validate:"required,max=100"`
	// Phone is optional; empty removes it.
	Phone *string `json:"phone" validate:"omitempty,max=20"`
}

type ChangePasswordRequest struct {
	// CurrentPassword is ignored for accounts without a password (Google).
	CurrentPassword string `json:"current_password" validate:"max=200"`
	NewPassword     string `json:"new_password" validate:"required,min=8,max=72"`
}

type AddressRequest struct {
	Label         string `json:"label" validate:"required,max=30"`
	RecipientName string `json:"recipient_name" validate:"required,max=100"`
	Phone         string `json:"phone" validate:"required,max=20"`
	AddressLine   string `json:"address_line" validate:"required,max=200"`
	// RegionCode is the village (kelurahan/desa) from /v1/regions; the server
	// fills in the province, city, district and village names.
	RegionCode string `json:"region_code" validate:"required,max=13" example:"31.71.01.1001"`
	// PostalCode defaults to the village's postal code when empty.
	PostalCode string `json:"postal_code" validate:"omitempty,len=5,numeric"`
	// Latitude and Longitude are the optional map pin: send both or neither.
	Latitude  *float64 `json:"latitude" validate:"omitempty,latitude"`
	Longitude *float64 `json:"longitude" validate:"omitempty,longitude"`
	Note      string   `json:"note" validate:"max=200"`
	// IsDefault makes this the default address; the default cannot be unset
	// directly, only replaced.
	IsDefault bool `json:"is_default"`
}

func (r AddressRequest) Entity(id string) entity.Address {
	return entity.Address{ID: id, Label: r.Label, RecipientName: r.RecipientName, Phone: r.Phone,
		AddressLine: r.AddressLine, RegionCode: r.RegionCode, PostalCode: r.PostalCode,
		Latitude: r.Latitude, Longitude: r.Longitude, Note: r.Note, IsDefault: r.IsDefault}
}

type AddressResponse struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	RecipientName string `json:"recipient_name"`
	Phone         string `json:"phone"`
	AddressLine   string `json:"address_line"`
	Village       string `json:"village"`
	District      string `json:"district"`
	City          string `json:"city"`
	Province      string `json:"province"`
	// RegionCode is empty only on addresses saved before regions existed.
	RegionCode string    `json:"region_code"`
	PostalCode string    `json:"postal_code"`
	Latitude   *float64  `json:"latitude"`
	Longitude  *float64  `json:"longitude"`
	Note       string    `json:"note"`
	IsDefault  bool      `json:"is_default"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func ToAddressResponse(a *entity.Address) AddressResponse {
	return AddressResponse{ID: a.ID, Label: a.Label, RecipientName: a.RecipientName, Phone: a.Phone,
		AddressLine: a.AddressLine, Village: a.Village, District: a.District, City: a.City, Province: a.Province,
		RegionCode: a.RegionCode, PostalCode: a.PostalCode, Latitude: a.Latitude, Longitude: a.Longitude,
		Note: a.Note, IsDefault: a.IsDefault, UpdatedAt: a.UpdatedAt}
}

type AddressListResponse struct {
	List []AddressResponse `json:"list"`
}

func ToAddressListResponse(items []entity.Address) AddressListResponse {
	out := AddressListResponse{List: make([]AddressResponse, len(items))}
	for i := range items {
		out.List[i] = ToAddressResponse(&items[i])
	}
	return out
}
