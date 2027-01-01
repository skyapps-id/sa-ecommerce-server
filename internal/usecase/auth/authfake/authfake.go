// Package authfake keeps admins, customers, sessions and addresses in memory
// for usecase tests.
package authfake

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/utils"
)

type Store struct {
	mu        sync.Mutex
	Admins    map[string]entity.Admin
	Customers map[string]entity.Customer
	Sessions  map[string]entity.Session
	Addresses map[string]entity.Address
	Links     map[string]entity.CustomerLink
	// Mails are the queued links, oldest first, with their language.
	Mails []Mail
}

// Mail is one email with a link.
type Mail struct {
	Kind   entity.EmailKind
	Link   entity.CustomerLink
	Locale string
}

func New() *Store {
	return &Store{Admins: map[string]entity.Admin{}, Customers: map[string]entity.Customer{},
		Sessions: map[string]entity.Session{}, Addresses: map[string]entity.Address{},
		Links: map[string]entity.CustomerLink{}}
}

type TM struct{}

func (TM) WithTransaction(_ context.Context, fn func(tx *gorm.DB) error) error { return fn(nil) }

// Admins

type AdminRepo struct{ *Store }

func (r AdminRepo) FindByID(_ context.Context, id string, _ ...*gorm.DB) (*entity.Admin, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.Admins[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return &a, nil
}

func (r AdminRepo) FindByEmail(_ context.Context, email string) (*entity.Admin, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.Admins {
		if a.Email == email {
			return &a, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r AdminRepo) List(context.Context, entity.AdminFilter) ([]entity.Admin, bool, error) {
	return nil, false, nil
}

func (r AdminRepo) Update(_ context.Context, _ *gorm.DB, a *entity.Admin) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Admins[a.ID] = *a
	return nil
}

func (r AdminRepo) UpdatePassword(_ context.Context, _ *gorm.DB, id, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	a := r.Admins[id]
	a.PasswordHash = hash
	r.Admins[id] = a
	return nil
}

// Create refuses a used email the way the database does.
func (r AdminRepo) Create(_ context.Context, _ *gorm.DB, a *entity.Admin) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.Admins {
		if x.Email == a.Email {
			return &pgconn.PgError{Code: "23505", ConstraintName: "uq_admins_email"}
		}
	}
	a.ID = utils.NewID()
	r.Admins[a.ID] = *a
	return nil
}

func (r AdminRepo) TouchLogin(_ context.Context, id string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	a := r.Admins[id]
	a.LastLoginAt = &at
	r.Admins[id] = a
	return nil
}

// Customers

type CustomerRepo struct{ *Store }

func (r CustomerRepo) FindByID(_ context.Context, id string, _ ...*gorm.DB) (*entity.Customer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.Customers[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return &c, nil
}

func (r CustomerRepo) FindByEmail(_ context.Context, email string) (*entity.Customer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.Customers {
		if c.Email == email && email != "" {
			return &c, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r CustomerRepo) LockForUpdate(context.Context, *gorm.DB, string) error { return nil }

func (r CustomerRepo) Unclaimed(_ context.Context, _ *gorm.DB, phone string) (*entity.Customer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.Customers {
		if c.Email == "" && !c.HasPassword() && c.Phone != nil && contact.PhoneKey(*c.Phone) == contact.PhoneKey(phone) {
			return &c, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r CustomerRepo) Claim(_ context.Context, _ *gorm.DB, c *entity.Customer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Customers[c.ID] = *c
	return nil
}

func (r CustomerRepo) Create(_ context.Context, _ *gorm.DB, c *entity.Customer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c.ID = utils.NewID()
	c.CreatedAt = clock.Now()
	r.Customers[c.ID] = *c
	return nil
}

func (r CustomerRepo) UpdateProfile(_ context.Context, c *entity.Customer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur := r.Customers[c.ID]
	cur.Name, cur.Phone = c.Name, c.Phone
	r.Customers[c.ID] = cur
	return nil
}

func (r CustomerRepo) UpdatePassword(_ context.Context, _ *gorm.DB, id, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur := r.Customers[id]
	cur.PasswordHash = hash
	r.Customers[id] = cur
	return nil
}

func (r CustomerRepo) SetEmailVerified(_ context.Context, _ *gorm.DB, id, email string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.Customers[id]
	if c.Email == email && c.EmailVerifiedAt == nil {
		c.EmailVerifiedAt = &at
		r.Customers[id] = c
	}
	return nil
}

func (r CustomerRepo) TouchLogin(_ context.Context, id string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.Customers[id]
	c.LastLoginAt = &at
	r.Customers[id] = c
	return nil
}

// Sessions

type SessionRepo struct{ *Store }

func (r SessionRepo) Create(_ context.Context, _ *gorm.DB, s *entity.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s.ID = utils.NewID()
	r.Sessions[s.ID] = *s
	return nil
}

func (r SessionRepo) FindByHash(_ context.Context, hash string) (*entity.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.Sessions {
		if s.TokenHash == hash {
			return &s, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r SessionRepo) Extend(_ context.Context, id string, expiresAt, usedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.Sessions[id]
	s.ExpiresAt, s.LastUsedAt = expiresAt, usedAt
	r.Sessions[id] = s
	return nil
}

func (r SessionRepo) DeleteByHash(_ context.Context, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, s := range r.Sessions {
		if s.TokenHash == hash {
			delete(r.Sessions, id)
		}
	}
	return nil
}

func (r SessionRepo) DeleteBySubject(_ context.Context, _ *gorm.DB, subjectType, subjectID, exceptID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, s := range r.Sessions {
		if s.SubjectType == subjectType && s.SubjectID == subjectID && id != exceptID {
			delete(r.Sessions, id)
		}
	}
	return nil
}

func (r SessionRepo) DeleteExpired(_ context.Context, subjectType, subjectID string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, s := range r.Sessions {
		if s.SubjectType == subjectType && s.SubjectID == subjectID && s.ExpiresAt.Before(now) {
			delete(r.Sessions, id)
		}
	}
	return nil
}

// Links

type LinkRepo struct{ *Store }

func (r LinkRepo) Create(_ context.Context, _ *gorm.DB, l *entity.CustomerLink) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	l.ID = utils.NewID()
	r.Links[l.ID] = *l
	return nil
}

func (r LinkRepo) Find(_ context.Context, id string) (*entity.CustomerLink, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l, ok := r.Links[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return &l, nil
}

func (r LinkRepo) Use(_ context.Context, _ *gorm.DB, id string, now time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l, ok := r.Links[id]
	if !ok || l.UsedAt != nil || !now.Before(l.ExpiresAt) {
		return false, nil
	}
	l.UsedAt = &now
	r.Links[id] = l
	return true, nil
}

func (r LinkRepo) UseAll(_ context.Context, _ *gorm.DB, customerID string, purpose entity.LinkPurpose, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, l := range r.Links {
		if l.CustomerID == customerID && l.Purpose == purpose && l.UsedAt == nil {
			l.UsedAt = &now
			r.Links[id] = l
		}
	}
	return nil
}

type AccountMail struct{ *Store }

func (m AccountMail) Link(_ context.Context, _ *gorm.DB, kind entity.EmailKind, l *entity.CustomerLink, locale string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Mails = append(m.Mails, Mail{kind, *l, locale})
	return nil
}

// Addresses

type AddressRepo struct{ *Store }

func (r AddressRepo) mine(customerID string) []entity.Address {
	var out []entity.Address
	for _, a := range r.Addresses {
		if a.CustomerID == customerID {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDefault != out[j].IsDefault {
			return out[i].IsDefault
		}
		return out[i].ID > out[j].ID // UUIDv7: newer sorts later
	})
	return out
}

func (r AddressRepo) List(_ context.Context, customerID string) ([]entity.Address, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.mine(customerID), nil
}

func (r AddressRepo) Find(_ context.Context, _ *gorm.DB, customerID, id string) (*entity.Address, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.Addresses[id]
	if !ok || a.CustomerID != customerID {
		return nil, gorm.ErrRecordNotFound
	}
	return &a, nil
}

func (r AddressRepo) Count(_ context.Context, _ *gorm.DB, customerID string) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return int64(len(r.mine(customerID))), nil
}

func (r AddressRepo) Newest(_ context.Context, _ *gorm.DB, customerID, exceptID string) (*entity.Address, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var best *entity.Address
	for _, a := range r.Addresses {
		if a.CustomerID == customerID && a.ID != exceptID && (best == nil || a.ID > best.ID) {
			a := a
			best = &a
		}
	}
	if best == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return best, nil
}

func (r AddressRepo) Create(_ context.Context, _ *gorm.DB, a *entity.Address) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	a.ID = utils.NewID()
	r.Addresses[a.ID] = *a
	return nil
}

func (r AddressRepo) Update(_ context.Context, _ *gorm.DB, a *entity.Address) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Addresses[a.ID] = *a
	return nil
}

func (r AddressRepo) Delete(_ context.Context, _ *gorm.DB, customerID, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a, ok := r.Addresses[id]; ok && a.CustomerID == customerID {
		delete(r.Addresses, id)
	}
	return nil
}

func (r AddressRepo) ClearDefault(_ context.Context, _ *gorm.DB, customerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, a := range r.Addresses {
		if a.CustomerID == customerID && a.IsDefault {
			a.IsDefault = false
			r.Addresses[id] = a
		}
	}
	return nil
}

func (r AddressRepo) SetDefault(_ context.Context, _ *gorm.DB, customerID, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a, ok := r.Addresses[id]; ok && a.CustomerID == customerID {
		a.IsDefault = true
		r.Addresses[id] = a
	}
	return nil
}

// Defaults counts default addresses, which must never exceed one.
func (s *Store) Defaults(customerID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, a := range s.Addresses {
		if a.CustomerID == customerID && a.IsDefault {
			n++
		}
	}
	return n
}
