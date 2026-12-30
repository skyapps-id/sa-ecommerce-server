package container_test

import (
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
)

// deliver runs the worker as if a minute had passed.
func (s *shop) deliver() {
	s.t.Helper()
	real := time.Now()
	clock.Set(func() time.Time { return real.Add(time.Minute) })
	defer clock.Set(nil)
	for {
		n, err := s.c.MailUsecase.Deliver(ctx)
		if err != nil {
			s.t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

func TestOrderEmailsEndToEnd(t *testing.T) {
	s := openShop(t)
	placed, err := s.order()
	if err != nil {
		t.Fatal(err)
	}
	o := placed.Order
	s.deliver()
	if err := s.pay(o); err != nil {
		t.Fatal(err)
	}
	uc := s.c.OrderUsecase
	if _, err := uc.AdminCancel(ctx, o.OrderNo, s.admin, usecase.AdminCancelInput{Reason: "Stok rusak"}); err != nil {
		t.Fatal(err)
	}
	// Two workers share the queue: nobody gets an email twice.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = s.c.MailUsecase.Deliver(ctx) }()
	}
	wg.Wait()
	s.deliver()

	got := ""
	for _, m := range s.c.MailSandbox.List("budi@mail.test") {
		got = m.Subject + "\n" + got
	}
	want := "Pesanan menunggu pembayaran · " + o.OrderNo + "\nPembayaran diterima · " + o.OrderNo + "\nPesanan dibatalkan · " + o.OrderNo + "\n"
	if strings.Count(got, "\n") != 3 || !strings.HasPrefix(got, strings.SplitAfter(want, "\n")[0]) || !strings.Contains(got, "Pembayaran diterima") {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}

	// The link in the email opens the order.
	first := s.c.MailSandbox.List("")[2]
	link := regexp.MustCompile(`/orders/([^?]+)\?token=(\S+)`).FindStringSubmatch(first.Text)
	if link == nil {
		t.Fatalf("no link in:\n%s", first.Text)
	}
	if _, err := uc.Get(ctx, link[1], usecase.OrderAccess{Token: link[2]}); err != nil {
		t.Fatal(err)
	}

	rows, more, err := s.c.MailUsecase.List(ctx, entity.EmailFilter{Statuses: []entity.EmailStatus{entity.EmailSent}, Query: o.OrderNo, Limit: 2})
	if err != nil || !more || len(rows) != 2 || *rows[0].OrderNo != o.OrderNo {
		t.Fatalf("list = %+v more %v, %v", rows, more, err)
	}
	if err := s.c.MailUsecase.Retry(ctx, rows[0].ID); bizCode(err) != "EMAIL_NOT_FAILED" {
		t.Fatalf("retry of a sent email: %v", err)
	}
	s.exec("UPDATE emails SET status = 'failed', sent_at = NULL, attempts = 7 WHERE id = ?", rows[0].ID)
	if err := s.c.MailUsecase.Retry(ctx, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	s.deliver()
	if n := len(s.c.MailSandbox.List("")); n != 4 {
		t.Fatalf("%d emails after the retry", n)
	}
}

func TestAccountLinksEndToEnd(t *testing.T) {
	s := openShop(t)
	who := entity.Client{IP: "203.0.113.9", Locale: "en"}
	auth := s.c.AuthUsecase
	c, _, err := auth.CustomerRegister(ctx, entity.Customer{Name: "Siti", Email: "siti@mail.test"}, "rahasia123", who)
	if err != nil {
		t.Fatal(err)
	}
	link := func(path string) string {
		t.Helper()
		s.deliver()
		m := s.c.MailSandbox.List(c.Email)[0]
		got := regexp.MustCompile("http://localhost:5173/en" + path + `\?token=(\S+)`).FindStringSubmatch(m.Text)
		if got == nil {
			t.Fatalf("no %s link in:\n%s", path, m.Text)
		}
		return got[1]
	}
	if err := auth.VerifyEmail(ctx, link("/verify-email")); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.c.AccountUsecase.Get(ctx, c.ID); a.EmailVerifiedAt == nil {
		t.Fatal("not verified")
	}
	if err := auth.ForgotPassword(ctx, c.Email, who); err != nil {
		t.Fatal(err)
	}
	reset := link("/reset-password")
	// Two tabs at once: one wins.
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = auth.ResetPassword(ctx, reset, "passwordbaru") }()
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("both or neither: %v / %v", errs[0], errs[1])
	}
	if _, _, err := auth.CustomerLogin(ctx, c.Email, "passwordbaru", who); err != nil {
		t.Fatal(err)
	}
}
