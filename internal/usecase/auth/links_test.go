package auth

import (
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/token"
	"sa-ecommerce/server/internal/usecase/auth/authfake"
)

func register(t *testing.T, e *env) (*entity.Customer, *entity.SessionToken) {
	t.Helper()
	en := client
	en.Locale = "en"
	c, tok, err := e.uc.CustomerRegister(ctx, entity.Customer{Name: "Budi", Email: "budi@mail.id"}, pw, en)
	if err != nil {
		t.Fatal(err)
	}
	return c, tok
}

// last is the newest email and the token in its link.
func (e *env) last() (authfake.Mail, string) {
	m := e.store.Mails[len(e.store.Mails)-1]
	return m, token.Sign(secret, string(m.Link.Purpose), m.Link.ID)
}

func TestResetPassword(t *testing.T) {
	e := newEnv(t)
	c, tok := register(t, e)
	if err := e.uc.ForgotPassword(ctx, " Budi@Mail.id", client); err != nil {
		t.Fatal(err)
	}
	m, first := e.last()
	if m.Kind != entity.EmailResetPassword || m.Link.Email != c.Email || !m.Link.ExpiresAt.Equal(e.now.Add(time.Hour)) {
		t.Fatalf("mail = %+v", m)
	}
	_ = e.uc.ForgotPassword(ctx, "budi@mail.id", client)
	_, second := e.last()

	wantCode(t, e.uc.ResetPassword(ctx, second, "short"), apperror.ValidationFailed)
	wantCode(t, e.uc.ResetPassword(ctx, second+"x", "passwordbaru"), apperror.LinkInvalid)
	if err := e.uc.ResetPassword(ctx, second, "passwordbaru"); err != nil {
		t.Fatal(err)
	}
	// Once only, and the older email is dead too.
	wantCode(t, e.uc.ResetPassword(ctx, second, "passwordlain"), apperror.LinkInvalid)
	wantCode(t, e.uc.ResetPassword(ctx, first, "passwordlain"), apperror.LinkInvalid)
	// Whoever was signed in is out; the address is proven.
	_, err := e.uc.CustomerAuthenticate(ctx, tok.Token)
	wantCode(t, err, apperror.Unauthorized)
	_, _, err = e.uc.CustomerLogin(ctx, c.Email, pw, client)
	wantCode(t, err, apperror.InvalidCredentials)
	got, _, err := e.uc.CustomerLogin(ctx, c.Email, "passwordbaru", client)
	if err != nil || got.EmailVerifiedAt == nil {
		t.Fatalf("login = %+v, %v", got, err)
	}
}

func TestResetPasswordUnblocksLogin(t *testing.T) {
	e := newEnv(t)
	c, _ := register(t, e)
	for range 5 {
		_, _, _ = e.uc.CustomerLogin(ctx, c.Email, "salah-terus", client)
	}
	_ = e.uc.ForgotPassword(ctx, c.Email, client)
	_, link := e.last()
	if err := e.uc.ResetPassword(ctx, link, "passwordbaru"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.uc.CustomerLogin(ctx, c.Email, "passwordbaru", client); err != nil {
		t.Fatal(err)
	}
}

func TestResetLinkExpires(t *testing.T) {
	e := newEnv(t)
	c, _ := register(t, e)
	_ = e.uc.ForgotPassword(ctx, c.Email, client)
	_, link := e.last()
	e.advance(time.Hour)
	wantCode(t, e.uc.ResetPassword(ctx, link, "passwordbaru"), apperror.LinkInvalid)
}

// An address without an account gets the same answers, limits included.
func TestForgotPasswordTellsNothing(t *testing.T) {
	e := newEnv(t)
	register(t, e)
	sent := len(e.store.Mails)
	for _, email := range []string{"nobody@mail.id", "budi@mail.id"} {
		for range 3 {
			if err := e.uc.ForgotPassword(ctx, email, client); err != nil {
				t.Fatalf("%s: %v", email, err)
			}
		}
		wantCode(t, e.uc.ForgotPassword(ctx, email, client), apperror.TooManyAttempts)
	}
	if n := len(e.store.Mails) - sent; n != 3 {
		t.Fatalf("%d emails, want only the account's 3", n)
	}
}

func TestVerifyEmail(t *testing.T) {
	e := newEnv(t)
	c, _ := register(t, e)
	m, link := e.last()
	if m.Kind != entity.EmailVerify || m.Locale != "en" {
		t.Fatalf("mail = %+v", m)
	}
	// A verification link is not a password link.
	wantCode(t, e.uc.ResetPassword(ctx, link, "passwordbaru"), apperror.LinkInvalid)
	for range 2 {
		if err := e.uc.VerifyEmail(ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	if e.store.Customers[c.ID].EmailVerifiedAt == nil {
		t.Fatal("not verified")
	}
	sent := len(e.store.Mails)
	if err := e.uc.SendVerification(ctx, c.ID, client); err != nil || len(e.store.Mails) != sent {
		t.Fatalf("sent to a verified address: %v", err)
	}
	wantCode(t, e.uc.VerifyEmail(ctx, "nonsense"), apperror.LinkInvalid)
}
