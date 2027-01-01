package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/token"
	"sa-ecommerce/server/internal/usecase/auth/authfake"
)

var ctx = context.Background()

var client = entity.Client{IP: "203.0.113.7", UserAgent: "test"}

const pw = "rahasia123"

var secret = []byte("0123456789abcdef0123456789abcdef")

type env struct {
	uc    *Usecase
	store *authfake.Store
	now   *time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	clock.Set(func() time.Time { return now })
	t.Cleanup(func() { clock.Set(nil) })

	s := authfake.New()
	uc := NewUsecase(authfake.AdminRepo{Store: s}, authfake.CustomerRepo{Store: s},
		authfake.SessionRepo{Store: s}, authfake.TM{},
		TTL{Admin: 12 * time.Hour, Customer: 30 * 24 * time.Hour}, DefaultLimits(),
		LinkDeps{Repo: authfake.LinkRepo{Store: s}, Mail: authfake.AccountMail{Store: s}, Secret: secret})
	return &env{uc: uc, store: s, now: &now}
}

func (e *env) advance(d time.Duration) { *e.now = e.now.Add(d) }

func wantCode(t *testing.T, err error, code string) *apperror.AppError {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
	return appErr
}

func strp(s string) *string { return &s }

func TestAdminLoginAndAuthenticate(t *testing.T) {
	e := newEnv(t)
	if _, err := e.uc.CreateAdmin(ctx, " Owner@Toko.ID ", "Owner", pw); err != nil {
		t.Fatal(err)
	}

	a, tok, err := e.uc.AdminLogin(ctx, "owner@toko.id", pw, client)
	if err != nil {
		t.Fatal(err)
	}
	if a.Email != "owner@toko.id" || tok.Token == "" || !tok.ExpiresAt.Equal(e.now.Add(12*time.Hour)) {
		t.Fatalf("login = %+v %+v", a, tok)
	}
	for _, s := range e.store.Sessions {
		if s.TokenHash == tok.Token || s.TokenHash != token.Hash(tok.Token) {
			t.Fatal("session must store only the token hash")
		}
		if s.IP != client.IP || s.UserAgent != "test" {
			t.Fatalf("session client = %q %q", s.IP, s.UserAgent)
		}
	}

	auth, err := e.uc.AdminAuthenticate(ctx, tok.Token)
	if err != nil || auth.Subject.ID != a.ID || auth.Renewed {
		t.Fatalf("authenticate = %+v, %v", auth, err)
	}

	// A customer endpoint does not accept an admin session.
	_, err = e.uc.CustomerAuthenticate(ctx, tok.Token)
	wantCode(t, err, apperror.Unauthorized)
}

func TestAdminLoginFailures(t *testing.T) {
	e := newEnv(t)
	a, _ := e.uc.CreateAdmin(ctx, "owner@toko.id", "Owner", pw)

	_, _, err := e.uc.AdminLogin(ctx, "owner@toko.id", "wrong-password", client)
	wantCode(t, err, apperror.InvalidCredentials)
	_, _, err = e.uc.AdminLogin(ctx, "nobody@toko.id", pw, client)
	wantCode(t, err, apperror.InvalidCredentials)

	// A deactivated admin cannot sign in, and live sessions stop working.
	_, tok, err := e.uc.AdminLogin(ctx, "owner@toko.id", pw, client)
	if err != nil {
		t.Fatal(err)
	}
	cur := e.store.Admins[a.ID]
	cur.IsActive = false
	e.store.Admins[a.ID] = cur
	_, _, err = e.uc.AdminLogin(ctx, "owner@toko.id", pw, client)
	wantCode(t, err, apperror.InvalidCredentials)
	_, err = e.uc.AdminAuthenticate(ctx, tok.Token)
	wantCode(t, err, apperror.Unauthorized)
}

func TestSessionExpiresAndSlides(t *testing.T) {
	e := newEnv(t)
	e.uc.CreateAdmin(ctx, "owner@toko.id", "Owner", pw)
	_, tok, _ := e.uc.AdminLogin(ctx, "owner@toko.id", pw, client)

	// More than half the TTL left: no write.
	e.advance(5 * time.Hour)
	auth, err := e.uc.AdminAuthenticate(ctx, tok.Token)
	if err != nil || auth.Renewed {
		t.Fatalf("at 5h renewed=%v err=%v", auth != nil && auth.Renewed, err)
	}

	// Less than half left: the expiry slides to now + TTL.
	e.advance(2 * time.Hour)
	auth, err = e.uc.AdminAuthenticate(ctx, tok.Token)
	if err != nil || !auth.Renewed || !auth.Session.ExpiresAt.Equal(e.now.Add(12*time.Hour)) {
		t.Fatalf("at 7h = %+v, %v", auth, err)
	}

	// Unused past the expiry: gone.
	e.advance(12 * time.Hour)
	_, err = e.uc.AdminAuthenticate(ctx, tok.Token)
	wantCode(t, err, apperror.Unauthorized)
	if len(e.store.Sessions) != 0 {
		t.Fatalf("expired session kept: %d", len(e.store.Sessions))
	}

	_, err = e.uc.AdminAuthenticate(ctx, "")
	wantCode(t, err, apperror.Unauthorized)
	_, err = e.uc.AdminAuthenticate(ctx, "not-a-token")
	wantCode(t, err, apperror.Unauthorized)
}

func TestLogout(t *testing.T) {
	e := newEnv(t)
	_, tok, err := e.uc.CustomerRegister(ctx, entity.Customer{Name: "Budi", Email: "budi@mail.id"}, pw, client)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.uc.Logout(ctx, tok.Token); err != nil {
		t.Fatal(err)
	}
	_, err = e.uc.CustomerAuthenticate(ctx, tok.Token)
	wantCode(t, err, apperror.Unauthorized)
	if err := e.uc.Logout(ctx, "unknown"); err != nil {
		t.Fatalf("logout of unknown token: %v", err)
	}
}

func TestLoginThrottle(t *testing.T) {
	e := newEnv(t)
	e.uc.CreateAdmin(ctx, "owner@toko.id", "Owner", pw)

	for i := 0; i < 5; i++ {
		_, _, err := e.uc.AdminLogin(ctx, "owner@toko.id", "wrong-password", client)
		wantCode(t, err, apperror.InvalidCredentials)
	}
	// Even the right password waits once the account is throttled.
	_, _, err := e.uc.AdminLogin(ctx, "OWNER@toko.id", pw, client)
	appErr := wantCode(t, err, apperror.TooManyAttempts)
	if appErr.Details["retry_after"] != "900" {
		t.Fatalf("retry_after = %q, want 900", appErr.Details["retry_after"])
	}

	// The block lifts when the window ends.
	e.advance(15 * time.Minute)
	if _, _, err := e.uc.AdminLogin(ctx, "owner@toko.id", pw, client); err != nil {
		t.Fatalf("after the window: %v", err)
	}
}

func TestLoginThrottlePerIP(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 20; i++ {
		email := "user" + string(rune('a'+i)) + "@toko.id"
		_, _, err := e.uc.CustomerLogin(ctx, email, pw, client)
		wantCode(t, err, apperror.InvalidCredentials)
	}
	_, _, err := e.uc.CustomerLogin(ctx, "fresh@toko.id", pw, client)
	wantCode(t, err, apperror.TooManyAttempts)

	other := entity.Client{IP: "198.51.100.1"}
	_, _, err = e.uc.CustomerLogin(ctx, "fresh@toko.id", pw, other)
	wantCode(t, err, apperror.InvalidCredentials)
}

func TestCustomerRegister(t *testing.T) {
	e := newEnv(t)
	c, tok, err := e.uc.CustomerRegister(ctx, entity.Customer{
		Name: "  Budi Santoso ", Email: "Budi@Mail.ID", Phone: strp("0812-3456-7890"),
	}, pw, client)
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Budi Santoso" || c.Email != "budi@mail.id" || *c.Phone != "081234567890" || !c.HasPassword() {
		t.Fatalf("customer = %+v", c)
	}
	auth, err := e.uc.CustomerAuthenticate(ctx, tok.Token)
	if err != nil || auth.Subject.ID != c.ID {
		t.Fatalf("authenticate = %+v, %v", auth, err)
	}

	_, _, err = e.uc.CustomerRegister(ctx, entity.Customer{Name: "B", Email: "BUDI@mail.id"}, pw, client)
	appErr := wantCode(t, err, apperror.EmailTaken)
	if appErr.Details["email"] != "taken" {
		t.Fatalf("details = %v", appErr.Details)
	}

	if _, _, err := e.uc.CustomerLogin(ctx, "budi@mail.id ", pw, client); err != nil {
		t.Fatalf("login: %v", err)
	}
}

func TestCustomerRegisterValidation(t *testing.T) {
	cases := []struct {
		name  string
		in    entity.Customer
		pw    string
		field string
	}{
		{"name", entity.Customer{Name: "  ", Email: "a@b.id"}, pw, "name"},
		{"email", entity.Customer{Name: "A", Email: "a@b"}, pw, "email"},
		{"disposable email", entity.Customer{Name: "A", Email: "Budi@YOPmail.com"}, pw, "email"},
		{"phone", entity.Customer{Name: "A", Email: "a@b.id", Phone: strp("123")}, pw, "phone"},
		{"short password", entity.Customer{Name: "A", Email: "a@b.id"}, "1234567", "password"},
		{"long password", entity.Customer{Name: "A", Email: "a@b.id"}, string(make([]byte, 73)), "password"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			_, _, err := e.uc.CustomerRegister(ctx, c.in, c.pw, client)
			appErr := wantCode(t, err, apperror.ValidationFailed)
			if _, ok := appErr.Details[c.field]; !ok {
				t.Fatalf("details = %v, want %s", appErr.Details, c.field)
			}
		})
	}
}

func TestRegisterThrottle(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 10; i++ {
		e.uc.CustomerRegister(ctx, entity.Customer{Name: "A", Email: "bad"}, pw, client)
	}
	_, _, err := e.uc.CustomerRegister(ctx, entity.Customer{Name: "A", Email: "ok@toko.id"}, pw, client)
	wantCode(t, err, apperror.TooManyAttempts)
}

// The store wrote the email down: only a link sent to it finishes the account.
func TestRegisterWithAStoresEmail(t *testing.T) {
	e := newEnv(t)
	store := &entity.Customer{Name: "Bu Sri", Email: "sri@mail.id"}
	authfake.CustomerRepo{Store: e.store}.Create(ctx, nil, store)
	_, tok, err := e.uc.CustomerRegister(ctx, entity.Customer{Name: "Orang Lain", Email: "Sri@mail.id"}, pw, client)
	wantCode(t, err, apperror.AccountSetupSent)
	if tok != nil || e.store.Customers[store.ID].PasswordHash != "" {
		t.Fatal("signed in without the link")
	}
	if m := e.store.Mails; len(m) != 1 || m[0].Link.CustomerID != store.ID || m[0].Link.Purpose != entity.LinkResetPassword {
		t.Fatalf("mails = %+v", m)
	}
}

// A Google-only account has no password; a password login must fail the same
// way as a wrong password.
func TestProviderOnlyCustomerCannotUsePassword(t *testing.T) {
	e := newEnv(t)
	authfake.CustomerRepo{Store: e.store}.Create(ctx, nil, &entity.Customer{Name: "G", Email: "g@gmail.com"})
	_, _, err := e.uc.CustomerLogin(ctx, "g@gmail.com", "", client)
	wantCode(t, err, apperror.InvalidCredentials)
	_, _, err = e.uc.CustomerLogin(ctx, "g@gmail.com", pw, client)
	wantCode(t, err, apperror.InvalidCredentials)
}

func TestCreateAdminRejectsDuplicates(t *testing.T) {
	e := newEnv(t)
	if _, err := e.uc.CreateAdmin(ctx, "owner@toko.id", "Owner", pw); err != nil {
		t.Fatal(err)
	}
	_, err := e.uc.CreateAdmin(ctx, "OWNER@toko.id", "Other", pw)
	wantCode(t, err, apperror.EmailTaken)
	_, err = e.uc.CreateAdmin(ctx, "staff@toko.id", "Staff", "short")
	wantCode(t, err, apperror.ValidationFailed)
}
