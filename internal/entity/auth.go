package entity

import "time"

// Admin is a back-office user (RFC 0006). All admins are equal in the MVP.
type Admin struct {
	ID           string
	Email        string
	Name         string
	PasswordHash string
	IsActive     bool
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Customer is a shopper account. PasswordHash is empty for accounts that only
// sign in with a provider such as Google.
type Customer struct {
	ID              string
	Email           string
	Name            string
	Phone           *string
	PasswordHash    string
	EmailVerifiedAt *time.Time
	AvatarURL       *string
	LastLoginAt     *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// HasPassword is false for provider-only accounts.
func (c *Customer) HasPassword() bool { return c.PasswordHash != "" }

// CustomerIdentity links a customer to a third-party sign-in (Google).
type CustomerIdentity struct {
	ID         string
	CustomerID string
	Provider   string
	Subject    string
	Email      string
	CreatedAt  time.Time
}

const (
	SubjectAdmin    = "admin"
	SubjectCustomer = "customer"
)

// Session is one signed-in device. The raw token is never stored.
type Session struct {
	ID          string
	TokenHash   string
	SubjectType string
	SubjectID   string
	UserAgent   string
	IP          string
	ExpiresAt   time.Time
	LastUsedAt  time.Time
	CreatedAt   time.Time
}

// Address is a saved shipping address. AreaID is the courier area (Biteship),
// filled in at checkout once shipping lands (RFC 0004 §6).
type Address struct {
	ID            string
	CustomerID    string
	Label         string
	RecipientName string
	Phone         string
	AddressLine   string
	District      string
	City          string
	Province      string
	PostalCode    string
	AreaID        *string
	Note          string
	IsDefault     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// MaxAddresses caps the saved addresses per customer.
const MaxAddresses = 10

// Client identifies the device behind a sign-in, for the sessions table.
type Client struct {
	IP        string
	UserAgent string
}

// SessionToken is handed to the client once, at sign-in.
type SessionToken struct {
	Token     string
	ExpiresAt time.Time
}

// Authenticated is a valid session and who it belongs to. Renewed means the
// expiry moved forward, so a cookie carrying it should be re-issued.
type Authenticated[T any] struct {
	Subject *T
	Session *Session
	Renewed bool
}
