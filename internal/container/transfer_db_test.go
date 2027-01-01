package container_test

import (
	"sync"
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
)

func idr(n int64) decimal.Decimal { return decimal.NewFromInt(n) }

// bca is a bank account that takes transfers, switched on.
func (s *shop) bca() string {
	s.t.Helper()
	id := s.account("BCA", entity.CashTypeBank)
	s.exec("UPDATE cash_accounts SET bank_name = 'BCA', account_number = '1234567890', account_holder = 'TOKO SA' WHERE id = ?", id)
	if err := s.c.TransferUsecase.Save(ctx, entity.TransferSettings{Enabled: true, AccountIDs: []string{id}}); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s *shop) byTransfer(bank string) (*entity.Order, usecase.OrderAccess) {
	s.t.Helper()
	placed, err := s.order()
	if err != nil {
		s.t.Fatal(err)
	}
	access := usecase.OrderAccess{Token: placed.AccessToken}
	if _, err := s.c.OrderUsecase.Pay(ctx, placed.Order.OrderNo, access, entity.TransferMethod(bank), "id"); err != nil {
		s.t.Fatal(err)
	}
	o, err := s.c.OrderUsecase.Get(ctx, placed.Order.OrderNo, access)
	if err != nil {
		s.t.Fatal(err)
	}
	return o, access
}

func TestTransferSettings(t *testing.T) {
	s := openShop(t)
	uc := s.c.TransferUsecase
	blank, till := s.account("KOSONG", entity.CashTypeBank), s.account("LACI", entity.CashTypeCash)
	for name, in := range map[string]entity.TransferSettings{
		"none chosen": {Enabled: true}, "no account number": {AccountIDs: []string{blank}}, "a till": {AccountIDs: []string{till}},
	} {
		if err := uc.Save(ctx, in); bizCode(err) != apperror.ValidationFailed {
			t.Errorf("%s: %v", name, err)
		}
	}
	bank := s.bca()
	if got, err := uc.Accounts(ctx); err != nil || len(got) != 1 || got[0].ID != bank {
		t.Fatalf("accounts = %+v, %v", got, err)
	}
	s.exec("UPDATE cash_accounts SET is_active = false WHERE id = ?", bank)
	if got, _ := uc.Accounts(ctx); len(got) != 0 {
		t.Errorf("a switched off account is offered: %+v", got)
	}
}

func TestTransferReachesTheBooks(t *testing.T) {
	s := openShop(t)
	if _, err := s.c.LedgerUsecase.SetStart(ctx, new(clock.Today())); err != nil {
		t.Fatal(err)
	}
	uc, bank := s.c.OrderUsecase, s.bca()
	proof := usecase.TransferProof{ContentType: "image/png", Image: []byte("png"), SenderName: "Siti"}

	o, access := s.byTransfer(bank)
	if !o.Total.Add(o.UniqueCode).Equal(idr(30000)) || !o.Payment.Amount.Equal(o.Total) {
		t.Fatalf("total %s, code %s, asked %s", o.Total, o.UniqueCode, o.Payment.Amount)
	}
	if _, err := uc.SubmitTransfer(ctx, o.OrderNo, access, proof); err != nil {
		t.Fatal(err)
	}
	if kind, image, err := uc.TransferProof(ctx, o.OrderNo); err != nil || kind != "image/png" || string(image) != "png" {
		t.Fatalf("proof = %s %s, %v", kind, image, err)
	}
	// It is found by its amount, however that is typed, and waits to be checked.
	dots := o.Total.StringFixed(0)
	for _, q := range []string{dots, "Rp " + dots[:2] + "." + dots[2:], dots[:2] + "." + dots[2:]} {
		if l, err := uc.AdminList(ctx, entity.AdminOrderFilter{Query: q}); err != nil || len(l.Orders) != 1 || l.Orders[0].ID != o.ID || !l.Orders[0].TransferReview {
			t.Errorf("search %q: %v %+v", q, err, l)
		}
	}
	if l, err := uc.AdminList(ctx, entity.AdminOrderFilter{TransferReview: true}); err != nil || len(l.Orders) != 1 || l.TransferReviews != 1 {
		t.Errorf("to check: %v %+v", err, l)
	}
	// Past its deadline it still waits for the store.
	s.exec("UPDATE orders SET expires_at = now() - interval '1 minute' WHERE id = ?", o.ID)
	if n, err := uc.ExpireDue(ctx); err != nil || n != 0 {
		t.Fatalf("expired %d, %v", n, err)
	}
	if _, err := uc.ReceiveTransfer(ctx, o.OrderNo, s.admin, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Process(ctx, o.OrderNo, s.admin); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Deliver(ctx, o.OrderNo, s.admin); err != nil {
		t.Fatal(err)
	}

	// Rounded up, 5.000 too much, and 2.000 short.
	sum := o.Total
	for _, sent := range []int64{30000, 35000, 28000} {
		x, _ := s.byTransfer(bank)
		amount := idr(sent)
		if _, err := uc.ReceiveTransfer(ctx, x.OrderNo, s.admin, &amount); err != nil {
			t.Fatalf("%d: %v", sent, err)
		}
		sum = sum.Add(amount)
	}
	// One that came after the order had expired is still filled.
	late, _ := s.byTransfer(bank)
	s.exec("UPDATE orders SET expires_at = now() - interval '1 minute' WHERE id = ?", late.ID)
	if n, err := uc.ExpireDue(ctx); err != nil || n != 1 {
		t.Fatalf("expired %d, %v", n, err)
	}
	if got, err := uc.ReceiveTransfer(ctx, late.OrderNo, s.admin, nil); err != nil || got.Status != entity.OrderPaid {
		t.Fatalf("late = %+v, %v", got, err)
	}
	sum = sum.Add(late.Total)

	// The account holds exactly what the bank received, with nothing to pay out.
	var balance, waiting, other, discount decimal.Decimal
	s.get(&balance, "SELECT balance FROM cash_accounts WHERE id = ?", bank)
	s.get(&waiting, "SELECT count(*) FROM payments WHERE requires_clearing")
	if !balance.Equal(sum) || !waiting.IsZero() {
		t.Errorf("balance %s, want %s; %s wait for a payout", balance, sum, waiting)
	}
	var wrong int
	s.get(&wrong, "SELECT count(*) FROM checkouts c WHERE total <> (SELECT sum(total) FROM orders WHERE checkout_id = c.id)")
	if wrong != 0 {
		t.Errorf("%d checkouts disagree with their orders", wrong)
	}
	s.journals()
	ledger := "SELECT COALESCE(sum(l.credit - l.debit), 0) FROM ledger_lines l JOIN ledger_journals j ON j.id = l.journal_id JOIN ledger_accounts a ON a.id = l.account_id WHERE "
	s.get(&other, ledger+"a.type = 'other_income'")
	s.get(&discount, ledger+"a.system_key = 'sales_discount'")
	if !other.Equal(idr(5000)) || !discount.Neg().Equal(o.UniqueCode) {
		t.Errorf("other income %s, sales discount %s, want 5000 and %s", other, discount.Neg(), o.UniqueCode)
	}
}

// Shoppers who check out at the same moment are never asked for the same amount.
func TestTransferAmountsAreUnique(t *testing.T) {
	s := openShop(t)
	bank := s.bca()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 8 {
				placed, err := s.order()
				if err == nil {
					_, err = s.c.OrderUsecase.Pay(ctx, placed.Order.OrderNo, usecase.OrderAccess{Token: placed.AccessToken}, entity.TransferMethod(bank), "id")
				}
				if err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	var all, different int
	s.get(&all, "SELECT count(*) FROM bank_transfers")
	s.get(&different, "SELECT count(DISTINCT amount) FROM bank_transfers")
	if all != 64 || different != all {
		t.Errorf("%d transfers ask for %d amounts", all, different)
	}
}
