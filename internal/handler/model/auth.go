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

type AdminResponse struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

func ToAdminResponse(a *entity.Admin) AdminResponse {
	return AdminResponse{ID: a.ID, Email: a.Email, Name: a.Name, LastLoginAt: a.LastLoginAt}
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
	District      string `json:"district" validate:"required,max=100"`
	City          string `json:"city" validate:"required,max=100"`
	Province      string `json:"province" validate:"required,max=100"`
	PostalCode    string `json:"postal_code" validate:"required,len=5,numeric"`
	Note          string `json:"note" validate:"max=200"`
	// IsDefault makes this the default address; the default cannot be unset
	// directly, only replaced.
	IsDefault bool `json:"is_default"`
}

func (r AddressRequest) Entity(id string) entity.Address {
	return entity.Address{ID: id, Label: r.Label, RecipientName: r.RecipientName, Phone: r.Phone,
		AddressLine: r.AddressLine, District: r.District, City: r.City, Province: r.Province,
		PostalCode: r.PostalCode, Note: r.Note, IsDefault: r.IsDefault}
}

type AddressResponse struct {
	ID            string    `json:"id"`
	Label         string    `json:"label"`
	RecipientName string    `json:"recipient_name"`
	Phone         string    `json:"phone"`
	AddressLine   string    `json:"address_line"`
	District      string    `json:"district"`
	City          string    `json:"city"`
	Province      string    `json:"province"`
	PostalCode    string    `json:"postal_code"`
	Note          string    `json:"note"`
	IsDefault     bool      `json:"is_default"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func ToAddressResponse(a *entity.Address) AddressResponse {
	return AddressResponse{ID: a.ID, Label: a.Label, RecipientName: a.RecipientName, Phone: a.Phone,
		AddressLine: a.AddressLine, District: a.District, City: a.City, Province: a.Province,
		PostalCode: a.PostalCode, Note: a.Note, IsDefault: a.IsDefault, UpdatedAt: a.UpdatedAt}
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
