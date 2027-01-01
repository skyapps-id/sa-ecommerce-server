package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Admin is a dashboard user (RFC 0006, 0021).
type Admin struct {
	ID           string
	Email        string
	Name         string
	PasswordHash string
	IsActive     bool
	// Role is nil only for one that was never given a role: they may do nothing.
	Role *Role
	// AllBranches reaches every branch and what belongs to the company; the
	// Owner always does. BranchIDs are for everyone else: none is no access.
	AllBranches bool
	BranchIDs   []string
	LastLoginAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Customer is a shopper, online or in a store. One a store added may have no
// email, and no password until they continue the account online (RFC 0015).
type Customer struct {
	ID string
	// Email is empty for some of those a store added.
	Email           string
	Name            string
	Phone           *string
	PasswordHash    string
	EmailVerifiedAt *time.Time
	AvatarURL       *string
	LastLoginAt     *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	// Address and Notes are the store's, not the shopper's own.
	Address string
	Notes   string
	// CreditLimit is the most they may owe the stores at once; nil is no limit.
	CreditLimit *decimal.Decimal
	// CreditAllowed: may buy on credit in a store.
	CreditAllowed bool
}

// HasPassword is false until the shopper sets one.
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

// Address is a saved shipping address. RegionCode is the village (RFC 0007);
// Province, City, District and Village are the names at the time of saving.
// Latitude and Longitude are the optional map pin, both set or both nil.
// AreaID is the courier area (Biteship), if shipping ever needs it.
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
	Village       string
	RegionCode    string
	PostalCode    string
	Latitude      *float64
	Longitude     *float64
	AreaID        *string
	Note          string
	IsDefault     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// MaxAddresses caps the saved addresses per customer.
const MaxAddresses = 20

// Client identifies the device behind a sign-in, for the sessions table.
type Client struct {
	IP        string
	UserAgent string
	// Locale is the language they read the store in, for emails.
	Locale string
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
