package container_test

import (
	"errors"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

func bizCode(err error) string {
	var ae *apperror.AppError
	if errors.As(err, &ae) {
		return ae.BizCode
	}
	return ""
}

func TestBankAccounts(t *testing.T) {
	s := openShop(t)
	uc := s.c.AccountUsecase
	siti, budi := s.customer("siti@mail.test"), s.customer("budi@mail.test")
	save := func(who, id, number string, def bool) *entity.BankAccount {
		t.Helper()
		a, err := uc.SaveBankAccount(ctx, who, entity.BankAccount{ID: id, BankCode: "014", AccountNumber: number, AccountHolder: " siti  aminah ", IsDefault: def})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	first := save(siti, "", "1234 5678-90", false)
	if !first.IsDefault || first.AccountNumber != "1234567890" || first.AccountHolder != "SITI AMINAH" || first.BankName != "BCA" {
		t.Fatalf("first = %+v", first)
	}
	for _, bad := range []entity.BankAccount{{BankCode: "x", AccountNumber: "1234567", AccountHolder: "SITI"},
		{BankCode: "014", AccountNumber: "12a4567", AccountHolder: "SITI"}, {BankCode: "014", AccountNumber: "1234567"}} {
		if _, err := uc.SaveBankAccount(ctx, siti, bad); bizCode(err) != apperror.ValidationFailed {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	if _, err := uc.SaveBankAccount(ctx, siti, entity.BankAccount{BankCode: "014", AccountNumber: "1234567890", AccountHolder: "SITI"}); bizCode(err) != apperror.BankAccountExists {
		t.Fatalf("twice: %v", err)
	}
	second := save(siti, "", "2222222", true)
	if a, _ := uc.DefaultBankAccount(ctx, nil, siti); a == nil || a.ID != second.ID {
		t.Fatalf("default = %+v", a)
	}
	if a := save(siti, second.ID, "2222223", false); !a.IsDefault || a.AccountNumber != "2222223" {
		t.Fatalf("changed = %+v", a)
	}
	// Someone else's account is not there.
	if _, err := uc.FindBankAccount(ctx, budi, first.ID); bizCode(err) != apperror.BankAccountNotFound {
		t.Fatalf("find another's: %v", err)
	}
	if err := uc.DeleteBankAccount(ctx, budi, first.ID); bizCode(err) != apperror.BankAccountNotFound {
		t.Fatalf("delete another's: %v", err)
	}
	if err := uc.DeleteBankAccount(ctx, siti, second.ID); err != nil {
		t.Fatal(err)
	}
	if a, _ := uc.DefaultBankAccount(ctx, nil, siti); a == nil || a.ID != first.ID {
		t.Fatalf("default after delete = %+v", a)
	}
	for _, n := range []string{"3000001", "3000002", "3000003", "3000004"} {
		save(siti, "", n, false)
	}
	if _, err := uc.SaveBankAccount(ctx, siti, entity.BankAccount{BankCode: "014", AccountNumber: "3000005", AccountHolder: "SITI"}); bizCode(err) != apperror.BankAccountLimitReached {
		t.Fatalf("sixth: %v", err)
	}
}

func (s *shop) customer(email string) string {
	s.t.Helper()
	id := utils.NewID()
	s.exec("INSERT INTO customers (id, email, name, password_hash) VALUES (?, ?, 'Siti', 'x')", id, email)
	return id
}

// paid places and pays an order, for a customer unless they are "".
func (s *shop) paid(customer string) (*entity.Order, usecase.OrderAccess) {
	s.t.Helper()
	placed, err := s.order()
	if err != nil {
		s.t.Fatal(err)
	}
	if err := s.pay(placed.Order); err != nil {
		s.t.Fatal(err)
	}
	access := usecase.OrderAccess{Token: placed.AccessToken, CustomerID: customer}
	if customer != "" {
		s.exec("UPDATE orders SET customer_id = ? WHERE id = ?", customer, placed.Order.ID)
	}
	return placed.Order, access
}

func TestRefundFlow(t *testing.T) {
	s := openShop(t)
	uc := s.c.OrderUsecase
	siti := s.customer("siti@mail.test")
	rows := func(want string, statuses ...entity.RefundStatus) []entity.RefundRow {
		t.Helper()
		out, more, err := uc.Refunds(ctx, entity.RefundFilter{Statuses: statuses})
		if err != nil || more {
			t.Fatalf("list %v: %v more %v", statuses, err, more)
		}
		got := ""
		for _, r := range out {
			got += r.OrderNo + ":" + string(r.Status) + " "
		}
		if got != want {
			t.Fatalf("list %v = %q, want %q", statuses, got, want)
		}
		return out
	}

	// The shopper cancels and types an account: it is kept for the next time.
	a, access := s.paid(siti)
	if _, err := uc.Cancel(ctx, a.OrderNo, access, usecase.CancelInput{Reason: "Salah"}); bizCode(err) != apperror.RefundAccountRequired {
		t.Fatalf("no account: %v", err)
	}
	o, err := uc.Cancel(ctx, a.OrderNo, access, usecase.CancelInput{Reason: "Salah", RefundAccount: &usecase.RefundAccountInput{
		BankCode: "014", AccountNumber: "1234567890", AccountHolder: "Siti", Save: true}})
	if err != nil || o.RefundState() != entity.RefundReady || !o.Money.Suggested.Equal(o.Total) {
		t.Fatalf("cancelled: %v %+v", err, o)
	}
	saved, _ := s.c.AccountUsecase.ListBankAccounts(ctx, siti)
	if len(saved) != 1 || saved[0].AccountNumber != "1234567890" {
		t.Fatalf("saved = %+v", saved)
	}

	// The store cancels: the saved account is used by itself.
	b, _ := s.paid(siti)
	if o, err = uc.AdminCancel(ctx, b.OrderNo, s.admin, usecase.AdminCancelInput{Reason: "Rusak"}); err != nil || o.RefundState() != entity.RefundReady {
		t.Fatalf("store cancelled: %v %+v", err, o)
	}

	// A guest has none: the order waits for one. Their link opens no saved accounts.
	c, guest := s.paid("")
	if o, err = uc.AdminCancel(ctx, c.OrderNo, s.admin, usecase.AdminCancelInput{Reason: "Rusak"}); err != nil || o.RefundState() != entity.RefundWaitingAccount {
		t.Fatalf("guest: %v %+v", err, o)
	}
	rows(c.OrderNo+":waiting_account ", entity.RefundWaitingAccount)
	rows(b.OrderNo+":ready "+a.OrderNo+":ready ", entity.RefundReady)
	if _, err := uc.SetRefundAccount(ctx, c.OrderNo, guest, usecase.RefundAccountInput{BankAccountID: saved[0].ID}); bizCode(err) != apperror.BankAccountNotFound {
		t.Fatalf("a guest with someone's saved account: %v", err)
	}
	typed := usecase.RefundAccountInput{BankCode: "008", AccountNumber: "9876543210", AccountHolder: "Tamu", Save: true}
	if o, err = uc.SetRefundAccount(ctx, c.OrderNo, guest, typed); err != nil || o.RefundState() != entity.RefundReady {
		t.Fatalf("guest gives one: %v %+v", err, o)
	}
	if o, err = uc.RejectRefundAccount(ctx, c.OrderNo, s.admin, "Nama tidak cocok"); err != nil || o.RefundAccount.RejectReason == "" {
		t.Fatalf("reject: %v %+v", err, o)
	}
	rows(c.OrderNo+":waiting_account ", entity.RefundWaitingAccount)

	// Sent: from the cash book, once.
	cash := utils.NewID()
	s.exec("INSERT INTO cash_accounts (id, code, name, type) VALUES (?, 'BCA-T', 'BCA Toko', 'bank')", cash)
	if o, err = uc.RefundDone(ctx, a.OrderNo, s.admin, entity.OrderRefundInput{Via: entity.RefundAccount, CashAccountID: cash}); err != nil || o.NeedsRefund {
		t.Fatalf("done: %v %+v", err, o)
	}
	if o, err = uc.Get(ctx, a.OrderNo, access); err != nil || o.RefundState() != entity.RefundDone || !o.Money.Refunded.Equal(o.Total) {
		t.Fatalf("done, as the shopper sees it: %v %+v", err, o)
	}
	if _, err := uc.SetRefundAccount(ctx, a.OrderNo, access, typed); bizCode(err) != apperror.OrderInvalidTransition {
		t.Fatalf("change after it was sent: %v", err)
	}
	done := rows(a.OrderNo+":done ", entity.RefundDone)
	if r := done[0]; !r.Amount.Equal(a.Total) || r.Via != "account" || r.CashAccount == "" || r.AccountNumber != "1234567890" || r.At.IsZero() {
		t.Fatalf("done row = %+v", r)
	}
	rows(c.OrderNo + ":waiting_account " + b.OrderNo + ":ready " + a.OrderNo + ":done ")
	if out, _, err := uc.Refunds(ctx, entity.RefundFilter{Query: "987654"}); err != nil || len(out) != 1 || out[0].OrderNo != c.OrderNo || !out[0].Amount.Equal(c.Total) {
		t.Fatalf("search: %v %+v", err, out)
	}
	if out, more, err := uc.Refunds(ctx, entity.RefundFilter{Page: 2, Limit: 1}); err != nil || !more || len(out) != 1 || out[0].OrderNo != b.OrderNo {
		t.Fatalf("page 2: %v %v %+v", err, more, out)
	}

	// Paid twice: only what is too much goes back.
	d, _ := s.paid(siti)
	s.exec("INSERT INTO payments (id, order_id, invoice_no, provider, amount, status, paid_at, expires_at) SELECT gen_random_uuid(), order_id, invoice_no || 'X', provider, 4000, 'paid', paid_at, expires_at FROM payments WHERE order_id = ?", d.ID)
	s.exec("UPDATE orders SET needs_refund = true WHERE id = ?", d.ID)
	out := rows(d.OrderNo+":waiting_account "+c.OrderNo+":waiting_account ", entity.RefundWaitingAccount)
	if out[0].Amount.String() != "4000" {
		t.Fatalf("paid twice: %s", out[0].Amount)
	}
}
