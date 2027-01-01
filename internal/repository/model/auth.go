package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

type Admin struct {
	ID           string `gorm:"primaryKey"`
	Email        string
	Name         string
	PasswordHash string
	IsActive     bool
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (Admin) TableName() string { return "admins" }

func (m *Admin) ToEntity() *entity.Admin {
	return &entity.Admin{ID: m.ID, Email: m.Email, Name: m.Name, PasswordHash: m.PasswordHash,
		IsActive: m.IsActive, LastLoginAt: m.LastLoginAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// AdminWithRole is an admin joined with their role; the role is null for none.
type AdminWithRole struct {
	Admin
	RoleID          *string
	RoleCode        *string
	RoleName        *string
	RolePermissions JSONStrings
	AllBranches     bool
	BranchIDs       JSONStrings `gorm:"column:branch_ids"`
}

func (m *AdminWithRole) ToEntity() *entity.Admin {
	a := m.Admin.ToEntity()
	a.AllBranches, a.BranchIDs = m.AllBranches, m.BranchIDs
	if m.RoleID != nil {
		a.Role = &entity.Role{ID: *m.RoleID, Code: deref(m.RoleCode), Name: deref(m.RoleName), Permissions: m.RolePermissions}
	}
	return a
}

type Role struct {
	ID          string `gorm:"primaryKey"`
	Code        *string
	Name        string
	Permissions JSONStrings
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Role) TableName() string { return "roles" }

func (m *Role) ToEntity() *entity.Role {
	return &entity.Role{ID: m.ID, Code: deref(m.Code), Name: m.Name, Permissions: m.Permissions,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func ToAdminModel(a *entity.Admin) *Admin {
	return &Admin{ID: a.ID, Email: a.Email, Name: a.Name, PasswordHash: a.PasswordHash, IsActive: a.IsActive}
}

type Customer struct {
	ID              string `gorm:"primaryKey"`
	Email           *string
	Name            string
	Phone           *string
	PasswordHash    *string
	EmailVerifiedAt *time.Time
	AvatarURL       *string
	LastLoginAt     *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	Address         string
	Notes           string
	CreditLimit     *decimal.Decimal
	// New customers always may: gorm leaves false to the database, which says true.
	CreditAllowed bool `gorm:"default:true"`
}

func (Customer) TableName() string { return "customers" }

func (m *Customer) ToEntity() *entity.Customer {
	c := &entity.Customer{ID: m.ID, Email: deref(m.Email), Name: m.Name, Phone: m.Phone,
		EmailVerifiedAt: m.EmailVerifiedAt, AvatarURL: m.AvatarURL, LastLoginAt: m.LastLoginAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt, Address: m.Address, Notes: m.Notes,
		CreditLimit: m.CreditLimit, CreditAllowed: m.CreditAllowed}
	if m.PasswordHash != nil {
		c.PasswordHash = *m.PasswordHash
	}
	return c
}

func ToCustomerModel(c *entity.Customer) *Customer {
	m := &Customer{ID: c.ID, Email: nilIfEmpty(c.Email), Name: c.Name, Phone: c.Phone,
		EmailVerifiedAt: c.EmailVerifiedAt, AvatarURL: c.AvatarURL, Address: c.Address, Notes: c.Notes,
		CreditLimit: c.CreditLimit, CreditAllowed: c.CreditAllowed}
	if c.PasswordHash != "" {
		m.PasswordHash = &c.PasswordHash
	}
	return m
}

type Session struct {
	ID          string `gorm:"primaryKey"`
	TokenHash   string
	SubjectType string
	SubjectID   string
	UserAgent   string
	IP          string
	ExpiresAt   time.Time
	LastUsedAt  time.Time
	CreatedAt   time.Time
}

func (Session) TableName() string { return "sessions" }

func (m *Session) ToEntity() *entity.Session {
	return &entity.Session{ID: m.ID, TokenHash: m.TokenHash, SubjectType: m.SubjectType,
		SubjectID: m.SubjectID, UserAgent: m.UserAgent, IP: m.IP, ExpiresAt: m.ExpiresAt,
		LastUsedAt: m.LastUsedAt, CreatedAt: m.CreatedAt}
}

func ToSessionModel(s *entity.Session) *Session {
	return &Session{ID: s.ID, TokenHash: s.TokenHash, SubjectType: s.SubjectType,
		SubjectID: s.SubjectID, UserAgent: s.UserAgent, IP: s.IP, ExpiresAt: s.ExpiresAt,
		LastUsedAt: s.LastUsedAt}
}

type Address struct {
	ID            string `gorm:"primaryKey"`
	CustomerID    string
	Label         string
	RecipientName string
	Phone         string
	AddressLine   string
	District      string
	City          string
	Province      string
	Village       string
	RegionCode    *string
	PostalCode    string
	Latitude      *float64
	Longitude     *float64
	AreaID        *string
	Note          string
	IsDefault     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (Address) TableName() string { return "customer_addresses" }

func (m *Address) ToEntity() *entity.Address {
	return &entity.Address{ID: m.ID, CustomerID: m.CustomerID, Label: m.Label,
		RecipientName: m.RecipientName, Phone: m.Phone, AddressLine: m.AddressLine,
		District: m.District, City: m.City, Province: m.Province, Village: m.Village,
		RegionCode: deref(m.RegionCode), PostalCode: m.PostalCode, Latitude: m.Latitude, Longitude: m.Longitude,
		AreaID: m.AreaID, Note: m.Note, IsDefault: m.IsDefault, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func ToAddressModel(a *entity.Address) *Address {
	return &Address{ID: a.ID, CustomerID: a.CustomerID, Label: a.Label,
		RecipientName: a.RecipientName, Phone: a.Phone, AddressLine: a.AddressLine,
		District: a.District, City: a.City, Province: a.Province, Village: a.Village,
		RegionCode: nilIfEmpty(a.RegionCode), PostalCode: a.PostalCode, Latitude: a.Latitude, Longitude: a.Longitude,
		AreaID: a.AreaID, Note: a.Note, IsDefault: a.IsDefault}
}
