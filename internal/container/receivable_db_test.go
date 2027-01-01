package container_test

import (
	"strconv"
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
	in.PaymentMethod, in.CustomerID, in.DueDate = entity.StorePayCredit, buyer, new(clock.Today().AddDate(0, 0, 30))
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

	sri := entity.CustomerInput{Name: " Bu Sri ", Phone: "0812-3000-4000", CreditLimit: new(rp(50000)), CreditAllowed: true}
	b, err := s.c.CustomerUsecase.Save(ctx, "", sri)
	must(err)
	if b.Name != "Bu Sri" || *b.Phone != "081230004000" || !b.CreditAllowed || !b.Owed.IsZero() {
		t.Errorf("customer = %+v", b)
	}
	_, err = s.c.CustomerUsecase.Save(ctx, "", entity.CustomerInput{Name: "Lain", Phone: "+62 812 3000 4000"})
	refused("same phone", apperror.CustomerExists, err)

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
		return uc.Pay(ctx, s.admin, entity.ReceivablePaymentInput{ClientID: client, CustomerID: b.ID, BranchID: first.BranchID, Method: entity.StorePayCash,
			CashAccountID: till, Amount: rp(amount), Allocations: to})
	}
	_, err = pay(45001, utils.NewID())
	refused("more than owed", apperror.PaymentExceedsDebt, err)
	_, err = pay(21000, utils.NewID(), entity.ReceivableAllocation{StoreSaleID: second.ID, Amount: rp(21000)})
	refused("more than the sale owes", apperror.PaymentExceedsDebt, err)
	_, err = uc.Pay(ctx, s.admin, entity.ReceivablePaymentInput{ClientID: utils.NewID(), CustomerID: b.ID, BranchID: first.BranchID,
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
	if err != nil || len(d.Sales) != 2 || d.Sales[0].ID != first.ID || d.Customer.Owed.String() != "30000" {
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

	sri.CreditAllowed = false
	_, err = s.c.CustomerUsecase.Save(ctx, b.ID, sri)
	must(err)
	_, err = s.sell(s.onCredit(b.ID, till, 1, 0))
	refused("no credit", apperror.CreditNotAllowed, err)
	in = s.sale(till, 10000, 1, s.variants[0])
	in.CustomerID = b.ID
	_, err = s.sell(in)
	must(err)
}

// Store sales earn points once paid, and the customer keeps them when they go
// on with the account online.
func TestStorePointsAndAccount(t *testing.T) {
	s := openShop(t)
	sales := s.c.StoreSaleUsecase
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	till := s.account("LACI", entity.CashTypeCash)
	c, err := s.c.CustomerUsecase.Save(ctx, "", entity.CustomerInput{Name: "Bu Sri", Phone: "081230004000", Notes: "langganan", CreditAllowed: true})
	must(err)
	points := func(when string, want int) {
		t.Helper()
		st, err := s.c.LoyaltyUsecase.Status(ctx, c.ID)
		must(err)
		if st.Points != want {
			t.Errorf("%s: %d points, want %d", when, st.Points, want)
		}
		if got := s.number("SELECT COALESCE(sum(points), 0) FROM point_entries WHERE customer_id = ?", c.ID); got != strconv.Itoa(want) {
			t.Errorf("%s: entries say %s, want %d", when, got, want)
		}
	}
	cash := s.sale(till, 10000, 3, s.variants[0])
	cash.CustomerID = c.ID
	sold, err := s.sell(cash)
	must(err)
	points("paid in cash", 3)
	if sold.Points != 3 {
		t.Errorf("the sale says %d points", sold.Points)
	}
	// Half the rate from now on: what was earned keeps the rate it had.
	set, err := s.c.LoyaltyUsecase.Settings(ctx)
	must(err)
	set.AmountPerPoint = decimal.NewFromInt(5000)
	_, err = s.c.LoyaltyUsecase.SaveSettings(ctx, *set)
	must(err)
	_, err = sales.Return(ctx, s.admin, sold.ID, entity.StoreSaleReturnInput{ClientID: utils.NewID(), CashAccountID: till, Reason: "x",
		Lines: []entity.StoreSaleReturnLineInput{{SaleLineID: sold.Lines[0].ID, Qty: decimal.NewFromInt(1), Restock: true}}})
	must(err)
	points("one returned", 2)

	owed, err := s.sell(s.onCredit(c.ID, till, 2, 5000))
	must(err)
	points("bought on credit", 2)
	pay := func(amount int64) *entity.ReceivablePayment {
		t.Helper()
		p, err := s.c.ReceivableUsecase.Pay(ctx, s.admin, entity.ReceivablePaymentInput{ClientID: utils.NewID(), CustomerID: c.ID, BranchID: owed.BranchID,
			Method: entity.StorePayCash, CashAccountID: till, Amount: decimal.NewFromInt(amount)})
		must(err)
		return p
	}
	pay(5000)
	points("paid in part", 2)
	last := pay(10000)
	points("paid off", 6)
	_, err = s.c.ReceivableUsecase.VoidPayment(ctx, s.admin, last.ID, "salah")
	must(err)
	points("owed again", 2)
	pay(10000)
	points("paid off again", 6)
	again, err := s.sell(cash)
	must(err)
	points("bought again", 12)
	_, err = sales.Void(ctx, s.admin, again.ID, "salah")
	must(err)
	points("voided", 6)

	d, err := s.c.CustomerUsecase.Get(ctx, c.ID)
	must(err)
	if d.Stats.StoreSales != 2 || d.Stats.StoreSpent.String() != "40000" || d.Stats.LastOrderAt == nil {
		t.Errorf("stats = %+v", d.Stats)
	}
	rows, _, err := s.c.CustomerUsecase.Pick(ctx, "+62 812-3000", 1, 20)
	if err != nil || len(rows) != 1 || rows[0].ID != c.ID {
		t.Errorf("found by phone: %+v %v", rows, err)
	}

	// The same phone, written another way, goes on with the account.
	phone := "+6281230004000"
	me, _, err := s.c.AuthUsecase.CustomerRegister(ctx, entity.Customer{Name: "Sri Wahyuni", Email: "sri@example.test", Phone: &phone}, "rahasia-sekali", entity.Client{})
	must(err)
	if me.ID != c.ID || me.Name != "Sri Wahyuni" {
		t.Errorf("signed up as %+v", me)
	}
	points("signed up", 6)
	d, err = s.c.CustomerUsecase.Get(ctx, c.ID)
	must(err)
	if d.Customer.Email != "sri@example.test" || d.Customer.Notes != "langganan\nNama di toko: Bu Sri" {
		t.Errorf("customer = %+v", d.Customer)
	}
	// From now on the phone proves nothing: it is a new account.
	other, _, err := s.c.AuthUsecase.CustomerRegister(ctx, entity.Customer{Name: "Lain", Email: "lain@example.test", Phone: &phone}, "rahasia-sekali", entity.Client{})
	if err != nil || other.ID == c.ID {
		t.Errorf("took over an account: %+v %v", other, err)
	}
	// What is theirs staff cannot change; what the store keeps they can.
	b, err := s.c.CustomerUsecase.Save(ctx, c.ID, entity.CustomerInput{Name: "X", Email: "x@example.test", Address: "Jl. Melati"})
	if err != nil || b.Name != "Sri Wahyuni" || b.Email != "sri@example.test" || b.Address != "Jl. Melati" || b.CreditAllowed {
		t.Errorf("changed by staff: %+v %v", b, err)
	}
}
