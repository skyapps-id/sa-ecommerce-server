package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// Emails are lowercase by the time they reach a repository.

type AdminRepository interface {
	// FindByID and FindByEmail load the role too.
	FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Admin, error)
	FindByEmail(ctx context.Context, email string) (*entity.Admin, error)
	List(ctx context.Context, f entity.AdminFilter) ([]entity.Admin, bool, error)
	// Create assigns a.ID (UUIDv7) and gives a.Role, found by its id or else its code.
	Create(ctx context.Context, tx *gorm.DB, a *entity.Admin) error
	// Update saves the name, email, is_active and role.
	Update(ctx context.Context, tx *gorm.DB, a *entity.Admin) error
	UpdatePassword(ctx context.Context, tx *gorm.DB, id, hash string) error
	TouchLogin(ctx context.Context, id string, at time.Time) error
}

type RoleRepository interface {
	// Lock makes changes to users and roles wait for each other until tx ends.
	Lock(ctx context.Context, tx *gorm.DB) error
	// List has the built-in roles first, with how many users each has.
	List(ctx context.Context) ([]entity.Role, error)
	Find(ctx context.Context, tx *gorm.DB, id string) (*entity.Role, error)
	// Create assigns r.ID (UUIDv7).
	Create(ctx context.Context, tx *gorm.DB, r *entity.Role) error
	Update(ctx context.Context, tx *gorm.DB, r *entity.Role) error
	Delete(ctx context.Context, tx *gorm.DB, id string) error
}

type AuditRepository interface {
	// Create assigns l.ID (UUIDv7).
	Create(ctx context.Context, l *entity.AuditLog) error
	// List has the newest first.
	List(ctx context.Context, f entity.AuditFilter) ([]entity.AuditLog, bool, error)
}

type CustomerRepository interface {
	FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Customer, error)
	FindByEmail(ctx context.Context, email string) (*entity.Customer, error)
	// LockForUpdate serializes writes that span a customer's rows (addresses).
	LockForUpdate(ctx context.Context, tx *gorm.DB, id string) error
	// Unclaimed is a customer a store added with this phone and no email, locked
	// until commit.
	Unclaimed(ctx context.Context, tx *gorm.DB, phone string) (*entity.Customer, error)
	// Claim saves the email, password, name, phone and notes of such a customer.
	Claim(ctx context.Context, tx *gorm.DB, c *entity.Customer) error
	// Create assigns c.ID (UUIDv7).
	Create(ctx context.Context, tx *gorm.DB, c *entity.Customer) error
	UpdateProfile(ctx context.Context, c *entity.Customer) error
	UpdatePassword(ctx context.Context, tx *gorm.DB, id, hash string) error
	// SetEmailVerified does nothing when the address changed or already was.
	SetEmailVerified(ctx context.Context, tx *gorm.DB, id, email string, at time.Time) error
	TouchLogin(ctx context.Context, id string, at time.Time) error
}

type SessionRepository interface {
	// Create assigns s.ID (UUIDv7).
	Create(ctx context.Context, tx *gorm.DB, s *entity.Session) error
	FindByHash(ctx context.Context, hash string) (*entity.Session, error)
	Extend(ctx context.Context, id string, expiresAt, usedAt time.Time) error
	DeleteByHash(ctx context.Context, hash string) error
	// DeleteBySubject signs a subject out everywhere except exceptID ("" for all).
	DeleteBySubject(ctx context.Context, tx *gorm.DB, subjectType, subjectID, exceptID string) error
	DeleteExpired(ctx context.Context, subjectType, subjectID string, now time.Time) error
}

// BankAccountRepository: callers lock the customer before they write.
type BankAccountRepository interface {
	// List has the default first, then newest first.
	List(ctx context.Context, tx *gorm.DB, customerID string) ([]entity.BankAccount, error)
	Create(ctx context.Context, tx *gorm.DB, a *entity.BankAccount) error
	Update(ctx context.Context, tx *gorm.DB, a *entity.BankAccount) error
	Delete(ctx context.Context, tx *gorm.DB, customerID, id string) error
	SetDefault(ctx context.Context, tx *gorm.DB, customerID, id string) error
	ClearDefault(ctx context.Context, tx *gorm.DB, customerID string) error
}

type AddressRepository interface {
	// List puts the default first, then newest.
	List(ctx context.Context, customerID string) ([]entity.Address, error)
	Find(ctx context.Context, tx *gorm.DB, customerID, id string) (*entity.Address, error)
	Count(ctx context.Context, tx *gorm.DB, customerID string) (int64, error)
	// Newest returns the most recent address other than exceptID, or ErrRecordNotFound.
	Newest(ctx context.Context, tx *gorm.DB, customerID, exceptID string) (*entity.Address, error)
	// Create assigns a.ID (UUIDv7).
	Create(ctx context.Context, tx *gorm.DB, a *entity.Address) error
	Update(ctx context.Context, tx *gorm.DB, a *entity.Address) error
	Delete(ctx context.Context, tx *gorm.DB, customerID, id string) error
	// ClearDefault unsets the customer's default, before another becomes default.
	ClearDefault(ctx context.Context, tx *gorm.DB, customerID string) error
	SetDefault(ctx context.Context, tx *gorm.DB, customerID, id string) error
}
