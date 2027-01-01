package container_test

import (
	"sync"
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/utils"
)

// onCredit is qty pieces at 10,000, due in 30 days, with a down payment into till.
func (s *shop) onCredit(buyer, till string, qty, down int64) entity.StoreSaleInput {
	in := s.sale("", 10000, qty, s.variants[0])
	in.PaymentMethod, in.BuyerID, in.DueDate = entity.StorePayCredit, buyer, new(clock.Today().AddDate(0, 0, 30))
	if down > 0 {
		in.CashAccountID, in.DownAmount = till, decimal.NewFromInt(down)
	}
	return in
}

func TestReceivables(t *testing.T) {
	s := openShop(t)
	uc, sales := s.c.ReceivableUsecase, s.c.StoreSaleUsecase
	rp := decimal.NewFromInt
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refused := func(what, code string, err error) {
		t.Helper()
		if got := bizCode(err); got != code {
			t.Errorf("%s: %q (%v), want %q", what, got, err, code)
		}
	}
	_, err := s.c.LedgerUsecase.SetStart(ctx, new(clock.Today()))
	must(err)
	s.journals()
	till, bank := s.account("LACI", entity.CashTypeCash), s.account("BCA", entity.CashTypeBank)
	// check compares the till, every debt and the books.
	check := func(when, cash, owed string) {
		t.Helper()
		s.journals()
		if got := s.number("SELECT balance FROM cash_accounts WHERE id = ?", till); got != cash {
			t.Errorf("%s: till %s, want %s", when, got, cash)
		}
		if got := s.number("SELECT COALESCE(sum(owed_amount), 0) FROM store_sales"); got != owed {
			t.Errorf("%s: owed %s, want %s", when, got, owed)
		}
		if got := s.number(`SELECT COALESCE(sum(l.debit - l.credit), 0) FROM ledger_lines l JOIN ledger_accounts a ON a.id = l.account_id
			WHERE a.system_key = 'receivable'`); got != owed {
			t.Errorf("%s: the ledger says %s is owed, want %s", when, got, owed)
		}
	}

	b, err := uc.SaveBuyer(ctx, "", entity.StoreBuyerInput{Name: " Bu Sri ", Phone: "0812", CreditLimit: new(rp(50000))})
	must(err)
	if b.Name != "Bu Sri" || !b.IsActive || !b.Owed.IsZero() {
		t.Errorf("buyer = %+v", b)
	}
	_, err = uc.SaveBuyer(ctx, "", entity.StoreBuyerInput{Name: "Lain", Phone: "0812"})
	refused("same phone", apperror.StoreBuyerPhoneTaken, err)

	in := s.onCredit("", till, 1, 0)
	_, err = s.sell(in)
	refused("nobody to owe it", apperror.ValidationFailed, err)
	in = s.onCredit(b.ID, till, 1, 0)
	in.DueDate = nil
	_, err = s.sell(in)
	refused("no due date", apperror.ValidationFailed, err)
	_, err = s.sell(s.onCredit(b.ID, till, 1, 10000))
	refused("paid in full is no credit", apperror.ValidationFailed, err)

	// 30,000 with 5,000 down; 20,000 more without.
	first, err := s.sell(s.onCredit(b.ID, till, 3, 5000))
	must(err)
	if first.OwedAmount.String() != "25000" || first.BuyerName != "Bu Sri" || first.CashAccount != "LACI" {
		t.Errorf("first = %+v", first)
	}
	_, err = s.sell(s.onCredit(b.ID, till, 3, 0))
	refused("over the limit", apperror.CreditLimitExceeded, err)
	second, err := s.sell(s.onCredit(b.ID, till, 2, 0))
	must(err)
	check("two sales", "5000", "45000")

	// Two at once cannot both take the 5,000 that is left.
	half := s.onCredit(b.ID, till, 1, 5000)
	var drafts [2]*entity.StoreSale
	for i := range drafts {
		drafts[i], err = sales.Save(ctx, s.admin, "", half)
		must(err)
	}
	var wg sync.WaitGroup
	var errs [2]error
	for i := range drafts {
		wg.Go(func() { _, errs[i] = sales.Post(ctx, s.admin, drafts[i].ID) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("sold at once: %v, %v", errs[0], errs[1])
	}
	check("at the limit", "10000", "50000")
	for i := range drafts {
		if errs[i] == nil {
			_, err = sales.Void(ctx, s.admin, drafts[i].ID, "salah")
			must(err)
		}
	}
	check("voided", "5000", "45000")

	pay := func(amount int64, client string, to ...entity.ReceivableAllocation) (*entity.ReceivablePayment, error) {
		return uc.Pay(ctx, s.admin, entity.ReceivablePaymentInput{ClientID: client, BuyerID: b.ID, BranchID: first.BranchID, Method: entity.StorePayCash,
			CashAccountID: till, Amount: rp(amount), Allocations: to})
	}
	_, err = pay(45001, utils.NewID())
	refused("more than owed", apperror.PaymentExceedsDebt, err)
	_, err = pay(21000, utils.NewID(), entity.ReceivableAllocation{StoreSaleID: second.ID, Amount: rp(21000)})
	refused("more than the sale owes", apperror.PaymentExceedsDebt, err)
	_, err = uc.Pay(ctx, s.admin, entity.ReceivablePaymentInput{ClientID: utils.NewID(), BuyerID: b.ID, BranchID: first.BranchID,
		Method: entity.StorePayCash, CashAccountID: bank, Amount: rp(1)})
	refused("cash into a bank", apperror.ValidationFailed, err)

	// Oldest first: all of the first, 5,000 of the second. Sent twice, paid once.
	once := utils.NewID()
	p, err := pay(30000, once)
	must(err)
	again, err := pay(30000, once)
	must(err)
	if again.ID != p.ID || len(p.Allocations) != 2 || p.Allocations[0].Amount.Add(p.Allocations[1].Amount).String() != "30000" {
		t.Errorf("payment = %+v, again %s", p, again.ID)
	}
	check("paid", "35000", "15000")
	_, err = sales.Void(ctx, s.admin, second.ID, "salah")
	refused("void a sale paid on", apperror.StoreSaleHasPayments, err)

	// 20,000 comes back of what owes 15,000: 5,000 is paid out.
	back := func(from *entity.StoreSale, qty int64, account string) (*entity.StoreSale, error) {
		return sales.Return(ctx, s.admin, from.ID, entity.StoreSaleReturnInput{ClientID: utils.NewID(), CashAccountID: account, Reason: "Batal",
			Lines: []entity.StoreSaleReturnLineInput{{SaleLineID: from.Lines[0].ID, Qty: rp(qty), Restock: true}}})
	}
	got, err := back(second, 1, "")
	must(err)
	if got.OwedAmount.String() != "5000" || got.Returns[0].DebtAmount.String() != "10000" || len(got.Payments) != 1 {
		t.Errorf("after a return: %+v", got)
	}
	check("one back", "35000", "5000")
	_, err = back(second, 1, "")
	refused("money back from nowhere", apperror.ValidationFailed, err)
	_, err = back(second, 1, till)
	must(err)
	check("all back", "30000", "0")

	rows, totals, err := uc.Receivables(ctx)
	if err != nil || len(rows) != 0 || !totals.Debt.IsZero() {
		t.Errorf("nothing owed: %+v %+v %v", rows, totals, err)
	}
	// The payment never happened: both sales are owed again.
	_, err = uc.VoidPayment(ctx, s.admin, p.ID, "uang palsu")
	must(err)
	_, err = uc.VoidPayment(ctx, s.admin, p.ID, "lagi")
	refused("voided twice", apperror.DocumentNotPosted, err)
	check("payment voided", "0", "30000")

	s.exec("UPDATE store_sales SET business_date = business_date - 50, due_date = due_date - 50 WHERE id = ?", first.ID)
	rows, totals, err = uc.Receivables(ctx)
	if err != nil || len(rows) != 1 || rows[0].Sales != 2 || totals.Overdue.String() != "25000" || totals.Debt.String() != "30000" {
		t.Errorf("receivables = %+v %+v %v", rows, totals, err)
	}
	d, err := uc.Debt(ctx, b.ID)
	if err != nil || len(d.Sales) != 2 || d.Sales[0].ID != first.ID || d.Buyer.Owed.String() != "30000" {
		t.Errorf("debt = %+v %v", d, err)
	}
	r, err := s.c.ReportUsecase.Table(ctx, "receivable-aging", nil, nil, "", "", 1, false)
	if err != nil || len(r.Rows) != 1 || r.Rows[0]["to30"] != "25000.00" || r.Totals["total"] != "30000.00" {
		t.Errorf("aging = %+v %v", r, err)
	}
	list, err := uc.ListPayments(ctx, entity.ReceivablePaymentFilter{Search: *first.Number})
	if err != nil || len(list.Items) != 1 || list.Items[0].Status != entity.PaymentVoided {
		t.Errorf("payments = %+v %v", list, err)
	}

	_, err = uc.SaveBuyer(ctx, b.ID, entity.StoreBuyerInput{Name: "Bu Sri", Phone: "0812"})
	must(err)
	_, err = s.sell(s.onCredit(b.ID, till, 1, 0))
	refused("switched off", apperror.StoreBuyerInactive, err)
}
