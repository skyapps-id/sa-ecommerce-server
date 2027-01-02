package auth

import (
	"context"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/password"
)

// throttle answers TOO_MANY_ATTEMPTS while either the account or the client
// address has used up its failed logins.
func (u *Usecase) throttle(emailKey, ip string) error {
	if blocked, wait := u.limits.LoginPerEmail.Blocked(emailKey); blocked {
		return errTooMany(wait)
	}
	if blocked, wait := u.limits.LoginPerIP.Blocked("ip:" + ip); blocked {
		return errTooMany(wait)
	}
	return nil
}

func (u *Usecase) failed(emailKey, ip string) error {
	u.limits.LoginPerEmail.Hit(emailKey)
	u.limits.LoginPerIP.Hit("ip:" + ip)
	return errBadCredentials()
}

// loginEmail normalizes the email; a malformed one cannot match an account.
func loginEmail(email string) (string, bool) {
	e, ok := contact.NormalizeEmail(email)
	return e, ok
}

// verify compares against hash, or the dummy hash when there is no account or
// no password, so every failed login costs the same.
func verify(pw, hash string) bool {
	if hash == "" {
		_ = password.Verify(pw, dummyHash())
		return false
	}
	return password.Verify(pw, hash) == nil
}

func (u *Usecase) AdminLogin(ctx context.Context, email, pw string, client entity.Client) (*entity.Admin, *entity.SessionToken, error) {
	e, _ := loginEmail(email)
	key := "admin:" + e
	if err := u.throttle(key, client.IP); err != nil {
		return nil, nil, err
	}

	a, err := u.admins.FindByEmail(ctx, e)
	if err != nil && !notFound(err) {
		return nil, nil, internal(ctx, "failed to load admin", err)
	}
	hash := ""
	if a != nil {
		hash = a.PasswordHash
	}
	if !verify(pw, hash) || !a.IsActive {
		// A demo password is public: wrong guesses must not lock the others out.
		if a != nil && a.Role != nil && a.Role.IsDemo() {
			u.limits.LoginPerIP.Hit("ip:" + client.IP)
			return nil, nil, errBadCredentials()
		}
		return nil, nil, u.failed(key, client.IP)
	}

	u.limits.LoginPerEmail.Reset(key)
	tok, err := u.signedIn(ctx, entity.SubjectAdmin, a.ID, u.ttl.Admin, client)
	if err != nil {
		return nil, nil, err
	}
	u.touch(ctx, func() error { return u.admins.TouchLogin(ctx, a.ID, clock.Now()) })
	return a, tok, nil
}

func (u *Usecase) CustomerLogin(ctx context.Context, email, pw string, client entity.Client) (*entity.Customer, *entity.SessionToken, error) {
	e, _ := loginEmail(email)
	key := "customer:" + e
	if err := u.throttle(key, client.IP); err != nil {
		return nil, nil, err
	}

	c, err := u.customers.FindByEmail(ctx, e)
	if err != nil && !notFound(err) {
		return nil, nil, internal(ctx, "failed to load customer", err)
	}
	hash := ""
	if c != nil {
		hash = c.PasswordHash
	}
	if !verify(pw, hash) {
		return nil, nil, u.failed(key, client.IP)
	}

	u.limits.LoginPerEmail.Reset(key)
	tok, err := u.signedIn(ctx, entity.SubjectCustomer, c.ID, u.ttl.Customer, client)
	if err != nil {
		return nil, nil, err
	}
	u.touch(ctx, func() error { return u.customers.TouchLogin(ctx, c.ID, clock.Now()) })
	return c, tok, nil
}
