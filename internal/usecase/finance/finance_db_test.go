package finance_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	repocash "sa-ecommerce/server/internal/repository/cash"
	repofinance "sa-ecommerce/server/internal/repository/finance"
	repoledger "sa-ecommerce/server/internal/repository/ledger"
	repostock "sa-ecommerce/server/internal/repository/stock"
	"sa-ecommerce/server/internal/testsql"
	"sa-ecommerce/server/internal/usecase"
	"sa-ecommerce/server/internal/usecase/cash"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/usecase/finance"
	"sa-ecommerce/server/internal/usecase/ledger"
	"sa-ecommerce/server/internal/usecase/numbering"
	"sa-ecommerce/server/internal/utils"
)

// These rules live in SQL as much as in Go, so they run on a real, throwaway
// database: TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable

type fixture struct {
	t    *testing.T
	db   *gorm.DB
	uc   *finance.Usecase
	cash *cash.Usecase
	till string
	bank string
}

var ctx = context.Background()

func rp(n int64) decimal.Decimal { return decimal.NewFromInt(n) }

func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	root, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "finance_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
	if _, err := root.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := driver.NewPostgresDB(u.String(), "silent")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() {
		_ = sqlDB.Close()
		if _, err := root.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Log(err)
		}
		_ = root.Close()
	})
	m := migration.NewMigrator(sqlDB)
	migration.RegisterAll(m)
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	tm := usecase.NewTransactionManager(db)
	cashRepo := repocash.NewRepository(db)
	journals := ledger.NewPosting(repoledger.NewRepository(db))
	engine := cashengine.New(cashRepo, journals)
	f := &fixture{t: t, db: db, cash: cash.NewUsecase(cashRepo, engine, tm),
		uc: finance.NewUsecase(finance.Deps{Repo: repofinance.NewRepository(db), Cash: cashRepo, Ledger: repoledger.NewRepository(db), CashBook: engine,
			Numbers: numbering.New(repostock.NewNumbering()), Journals: journals, TM: tm})}
	f.till = f.account("LACI", entity.CashTypeCash, 100000)
	f.bank = f.account("BCA", entity.CashTypeBank, 1000000)
	return f
}

func (f *fixture) account(code string, kind entity.CashAccountType, opening int64) string {
	f.t.Helper()
	a, err := f.cash.SaveAccount(ctx, "", "", entity.CashAccountInput{Code: code, Name: code, Type: kind, Opening: rp(opening)})
	if err != nil {
		f.t.Fatal(err)
	}
	return a.ID
}

func (f *fixture) wantBalance(id string, want int64) {
	f.t.Helper()
	var balance, sum decimal.Decimal
	if err := f.db.Raw(`SELECT balance, (SELECT COALESCE(sum(amount), 0) FROM cash_account_entries WHERE cash_account_id = a.id)
		FROM cash_accounts a WHERE id = ?`, id).Row().Scan(&balance, &sum); err != nil {
		f.t.Fatal(err)
	}
	if !balance.Equal(rp(want)) || !sum.Equal(balance) {
		f.t.Fatalf("balance %s, ledger %s, want %d", balance, sum, want)
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var ae *apperror.AppError
	if !errors.As(err, &ae) || ae.BizCode != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
}

func (f *fixture) record(in entity.CashTransactionInput) *entity.CashTransaction {
	f.t.Helper()
	if in.ClientID == "" {
		in.ClientID = utils.NewID()
	}
	t, err := f.uc.CreateTransaction(ctx, "", in)
	if err != nil {
		f.t.Fatalf("%s: %v", in.Type, err)
	}
	return t
}

func (f *fixture) order(status entity.OrderStatus, total int64) *entity.Order {
	f.t.Helper()
	o := &entity.Order{ID: utils.NewID(), Status: status, Total: rp(total)}
	o.OrderNo = "SA-" + o.ID[24:]
	if err := f.db.Exec(testsql.Checkout+`INSERT INTO orders (id, order_no, status, contact_name, email, phone, courier_code, courier_name,
		courier_service, service_name, subtotal, shipping_cost, total, total_weight_gram, checkout_id, branch_id, expires_at)
		VALUES (?, ?, ?, 'a', 'a@b.c', '1', 'x', 'x', 'x', 'x', ?, 0, ?, 1, `+testsql.OrderKeys+`, now())`,
		o.ID, o.OrderNo, status, total, total).Error; err != nil {
		f.t.Fatal(err)
	}
	return o
}

// pay records a paid attempt the way the order flow does.
func (f *fixture) pay(o *entity.Order, method string, amount int64) *entity.Payment {
	f.t.Helper()
	p := &entity.Payment{ID: utils.NewID(), Parts: []entity.PaymentPart{{OrderID: o.ID, Amount: rp(amount)}}, Provider: "doku", Method: &method, Amount: rp(amount)}
	err := f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(testsql.Payment("id, provider, invoice_no, method, amount, status, expires_at, paid_at",
			"?, 'doku', ?, ?, ?, 'paid', now(), clock_timestamp()"), o.ID, p.ID, p.ID, method, amount, o.ID).Error; err != nil {
			return err
		}
		return f.uc.Received(ctx, tx, o, p)
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) refund(o *entity.Order, in entity.OrderRefundInput) (r *entity.OrderRefund, err error) {
	err = f.db.Transaction(func(tx *gorm.DB) error {
		r, err = f.uc.Refund(ctx, tx, "", o, in)
		return err
	})
	return r, err
}

func (f *fixture) category() *string {
	f.t.Helper()
	list, err := f.uc.Categories(ctx, true)
	if err != nil || len(list) != 14 {
		f.t.Fatalf("categories: %v %d", err, len(list))
	}
	return &list[0].ID
}

func TestCashTransactions(t *testing.T) {
	f := setup(t)
	expense := entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.bank, Amount: rp(425000),
		ExpenseCategoryID: f.category(), Payee: "PLN"}
	first := f.record(expense)
	if first.ExpenseCategory == "" || !strings.HasPrefix(first.Number, "KB-") {
		t.Fatalf("expense = %+v", first)
	}
	f.wantBalance(f.bank, 575000)

	f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.till, Amount: rp(20000)})
	f.record(entity.CashTransactionInput{Type: entity.CashTxCapitalIn, CashAccountID: f.till, Amount: rp(30000)})
	f.record(entity.CashTransactionInput{Type: entity.CashTxOwnerDraw, CashAccountID: f.till, Amount: rp(50000)})
	f.wantBalance(f.till, 100000)
	move := f.record(entity.CashTransactionInput{Type: entity.CashTxTransfer, CashAccountID: f.till, ToCashAccountID: &f.bank, Amount: rp(60000)})
	f.wantBalance(f.till, 40000)
	f.wantBalance(f.bank, 635000)

	// Real money never goes below 0, and a refused document leaves nothing behind.
	_, err := f.uc.CreateTransaction(ctx, "", entity.CashTransactionInput{ClientID: "x", Type: entity.CashTxOwnerDraw,
		CashAccountID: f.till, Amount: rp(40001)})
	wantCode(t, err, apperror.CashAccountInsufficient)
	f.wantBalance(f.till, 40000)

	counted := rp(38500)
	adj := f.record(entity.CashTransactionInput{Type: entity.CashTxAdjustment, CashAccountID: f.till, CountedBalance: &counted,
		Description: "Selisih hitung"})
	if !adj.Amount.Equal(rp(-1500)) {
		t.Fatalf("adjustment = %s", adj.Amount)
	}
	f.wantBalance(f.till, 38500)

	if _, err := f.uc.VoidTransaction(ctx, "", move.ID, "Salah akun"); err != nil {
		t.Fatal(err)
	}
	f.wantBalance(f.till, 98500)
	f.wantBalance(f.bank, 575000)
	_, err = f.uc.VoidTransaction(ctx, "", move.ID, "Lagi")
	wantCode(t, err, apperror.DocumentNotPosted)

	for name, in := range map[string]entity.CashTransactionInput{
		"no category":  {Type: entity.CashTxExpense, CashAccountID: f.bank, Amount: rp(1)},
		"same account": {Type: entity.CashTxTransfer, CashAccountID: f.bank, ToCashAccountID: &f.bank, Amount: rp(1)},
		"zero":         {Type: entity.CashTxOtherIncome, CashAccountID: f.bank},
		"cents":        {Type: entity.CashTxOtherIncome, CashAccountID: f.bank, Amount: decimal.RequireFromString("1.5")},
	} {
		in.ClientID = "bad-" + name
		if _, err := f.uc.CreateTransaction(ctx, "", in); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	list, err := f.uc.ListTransactions(ctx, entity.CashTransactionFilter{AccountID: f.bank, Search: "pln"})
	if err != nil || len(list.Items) != 1 || list.Items[0].ID != first.ID {
		t.Fatalf("list = %v %+v", err, list)
	}
}

func TestSameClientIDPostsOnce(t *testing.T) {
	f := setup(t)
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := f.uc.CreateTransaction(ctx, "", entity.CashTransactionInput{ClientID: "same",
				Type: entity.CashTxOtherIncome, CashAccountID: f.bank, Amount: rp(5000)})
			if err != nil {
				t.Error(err)
				return
			}
			ids[i] = got.ID
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("ids differ: %v", ids)
		}
	}
	f.wantBalance(f.bank, 1005000)
}

// busy runs each job n times at once; a deadlock shows up as a failed job.
func busy(t *testing.T, n int, jobs ...func(i int) error) {
	t.Helper()
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, job := range jobs {
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if err := job(i); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	close(start)
	wg.Wait()
}

// Refunds of different orders share nothing but the account they are paid from.
func TestRefundsFromOneAccountAtOnce(t *testing.T) {
	f := setup(t)
	const n = 30
	orders := make([]*entity.Order, n)
	for i := range orders {
		orders[i] = f.order(entity.OrderCancelled, 1000)
		f.pay(orders[i], "QRIS", 1000)
	}
	busy(t, n, func(i int) error {
		_, err := f.refund(orders[i], entity.OrderRefundInput{Via: entity.RefundAccount, CashAccountID: f.bank})
		return err
	})
	f.wantBalance(f.bank, 1000000-n*1000)
}

// A count takes the balance as it stands while other documents move it.
func TestOneAccountBusyWithEveryDocument(t *testing.T) {
	f := setup(t)
	const n = 20
	record := func(in entity.CashTransactionInput) error {
		in.ClientID = utils.NewID()
		_, err := f.uc.CreateTransaction(ctx, "", in)
		return err
	}
	busy(t, n,
		func(int) error {
			return record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.bank, Amount: rp(700)})
		},
		func(int) error {
			return record(entity.CashTransactionInput{Type: entity.CashTxTransfer, CashAccountID: f.bank, ToCashAccountID: &f.till, Amount: rp(300)})
		},
		func(int) error {
			return record(entity.CashTransactionInput{Type: entity.CashTxTransfer, CashAccountID: f.till, ToCashAccountID: &f.bank, Amount: rp(300)})
		},
		func(i int) error {
			counted := rp(int64(2000001 + i))
			return record(entity.CashTransactionInput{Type: entity.CashTxAdjustment, CashAccountID: f.bank, CountedBalance: &counted, Description: "Hitung"})
		})
	f.wantBalance(f.till, 100000)
	// Every entry carries on from the one before it.
	var broken int64
	if err := f.db.Raw(`SELECT count(*) FROM (
		SELECT balance_after - amount AS before, a.id, a.balance_after,
		       EXISTS (SELECT 1 FROM cash_account_entries b WHERE b.cash_account_id = a.cash_account_id
		               AND b.id <> a.id AND b.balance_after = a.balance_after - a.amount) AS follows
		FROM cash_account_entries a WHERE cash_account_id = ? AND entry_type <> 'opening') e WHERE NOT follows`,
		f.bank).Scan(&broken).Error; err != nil {
		t.Fatal(err)
	}
	if broken != 0 {
		t.Errorf("%d entries do not follow another", broken)
	}
	var balance, sum decimal.Decimal
	if err := f.db.Raw(`SELECT balance, (SELECT sum(amount) FROM cash_account_entries WHERE cash_account_id = a.id)
		FROM cash_accounts a WHERE id = ?`, f.bank).Row().Scan(&balance, &sum); err != nil {
		t.Fatal(err)
	}
	if !balance.Equal(sum) {
		t.Errorf("balance %s, ledger %s", balance, sum)
	}
}

func TestPayout(t *testing.T) {
	f := setup(t)
	a, b := f.order(entity.OrderPaid, 100000), f.order(entity.OrderCancelled, 50000)
	pa, pb := f.pay(a, "QRIS", 100000), f.pay(b, "VA_BCA", 50000)
	f.wantBalance(f.bank, 1000000)

	channels, err := f.uc.Channels(ctx)
	if err != nil || len(channels) != 2 || !channels[0].RequiresClearing {
		t.Fatalf("channels = %v %+v", err, channels)
	}
	for _, c := range channels {
		c.CashAccountID = &f.bank
		if c.Method == "QRIS" {
			c.MdrPercent = decimal.RequireFromString("0.7")
		} else {
			c.MdrFlat = rp(4000)
		}
		if _, err := f.uc.SaveChannel(ctx, c.ID, c); err != nil {
			t.Fatal(err)
		}
	}

	// Refunded at the gateway: it comes off the next payout.
	part := rp(20000)
	r, err := f.refund(b, entity.OrderRefundInput{Via: entity.RefundGateway, Amount: &part})
	if err != nil {
		t.Fatal(err)
	}
	m, err := f.uc.Of(ctx, nil, b)
	if err != nil || !m.Suggested.Equal(rp(30000)) || !m.GatewayRefund || len(m.Refunds) != 1 {
		t.Fatalf("money = %v %+v", err, m)
	}
	tooMuch := rp(30001)
	_, err = f.refund(b, entity.OrderRefundInput{Via: entity.RefundGateway, Amount: &tooMuch})
	wantCode(t, err, apperror.RefundExceedsPaid)

	if err := f.db.Exec("UPDATE payments SET paid_date = paid_date - 5 WHERE id = ?", pa.ID).Error; err != nil {
		t.Fatal(err)
	}
	out, err := f.uc.Outstanding(ctx)
	if err != nil || len(out) != 2 {
		t.Fatalf("outstanding = %v %+v", err, out)
	}
	if q := out[0]; !q.Amount.Equal(rp(100000)) || q.AgedCount != 1 || !q.AgedAmount.Equal(rp(100000)) {
		t.Fatalf("qris = %+v", q)
	}
	if v := out[1]; !v.Amount.Equal(rp(30000)) || v.Count != 2 || v.AgedCount != 0 {
		t.Fatalf("va = %+v", v)
	}
	items, more, err := f.uc.PendingItems(ctx, "doku", "")
	if err != nil || more || len(items) != 3 || items[0].ID != pa.ID || !items[0].Fee.Equal(rp(700)) {
		t.Fatalf("pending = %v %+v", err, items)
	}

	in := entity.ClearingSettlementInput{ClientID: "po-1", CashAccountID: f.bank, Fee: rp(4700), ReferenceNo: "MUT-1",
		PaymentIDs: []string{pa.ID, pb.ID}, RefundIDs: []string{r.ID}}
	s, err := f.uc.CreateSettlement(ctx, "", in)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Gross.Equal(rp(130000)) || !s.Net.Equal(rp(125300)) || !s.FeeExpected.Equal(rp(4700)) || len(s.Lines) != 3 || s.ItemCount != 3 {
		t.Fatalf("payout = %+v", s)
	}
	f.wantBalance(f.bank, 1125300)
	again, err := f.uc.CreateSettlement(ctx, "", in)
	if err != nil || again.ID != s.ID {
		t.Fatalf("retry = %v", err)
	}
	in.ClientID = "po-2"
	_, err = f.uc.CreateSettlement(ctx, "", in)
	wantCode(t, err, apperror.ClearingItemTaken)

	if _, err := f.uc.CancelSettlement(ctx, "", s.ID, "Salah pilih"); err != nil {
		t.Fatal(err)
	}
	f.wantBalance(f.bank, 1000000)
	// The items wait again; a refund alone cannot be paid out.
	_, err = f.uc.CreateSettlement(ctx, "", entity.ClearingSettlementInput{ClientID: "po-3", CashAccountID: f.bank, RefundIDs: []string{r.ID}})
	wantCode(t, err, apperror.ClearingInvalidAmount)
	in.Fee = rp(130001)
	_, err = f.uc.CreateSettlement(ctx, "", in)
	wantCode(t, err, apperror.ClearingInvalidAmount)
	in.Fee = rp(0)
	if _, err = f.uc.CreateSettlement(ctx, "", in); err != nil {
		t.Fatal(err)
	}
	f.wantBalance(f.bank, 1130000)
}

func TestTwoPayoutsCannotShareAnItem(t *testing.T) {
	f := setup(t)
	p := f.pay(f.order(entity.OrderPaid, 100000), "QRIS", 100000)
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.uc.CreateSettlement(ctx, "", entity.ClearingSettlementInput{ClientID: fmt.Sprint("c", i),
				CashAccountID: f.bank, PaymentIDs: []string{p.ID}})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else {
			wantCode(t, err, apperror.ClearingItemTaken)
		}
	}
	if ok != 1 {
		t.Fatalf("%d payouts took the item", ok)
	}
	f.wantBalance(f.bank, 1100000)
}

func TestDirectChannelAndAccountRefund(t *testing.T) {
	f := setup(t)
	o := f.order(entity.OrderPaid, 70000)
	f.pay(o, "TRANSFER", 70000)
	c, err := f.uc.Channels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	in := c[0]
	in.RequiresClearing = false
	_, err = f.uc.SaveChannel(ctx, in.ID, in)
	wantCode(t, err, apperror.ValidationFailed)
	in.CashAccountID = &f.bank
	if _, err := f.uc.SaveChannel(ctx, in.ID, in); err != nil {
		t.Fatal(err)
	}
	// The shopper pays the same order twice; the second one lands at once.
	f.pay(o, "TRANSFER", 70000)
	f.wantBalance(f.bank, 1070000)
	_, err = f.refund(o, entity.OrderRefundInput{Via: entity.RefundGateway})
	wantCode(t, err, apperror.ValidationFailed)
	r, err := f.refund(o, entity.OrderRefundInput{Via: entity.RefundAccount, CashAccountID: f.bank})
	if err != nil || !r.Amount.Equal(rp(70000)) {
		t.Fatalf("refund = %v %+v", err, r)
	}
	f.wantBalance(f.bank, 1000000)

	// An account switched off since must not refuse a shopper's payment.
	if err := f.db.Exec("UPDATE cash_accounts SET is_active = false WHERE id = ?", f.bank).Error; err != nil {
		t.Fatal(err)
	}
	f.pay(f.order(entity.OrderPaid, 1000), "TRANSFER", 1000)
	out, err := f.uc.Outstanding(ctx)
	if err != nil || len(out) != 1 || out[0].Count != 2 {
		t.Fatalf("outstanding = %v %+v", err, out)
	}
}

func TestBankReconciliation(t *testing.T) {
	f := setup(t)
	today := clock.Today()
	expense := f.record(entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.bank, Amount: rp(150000),
		ExpenseCategoryID: f.category()})
	start := func(day time.Time, balance int64) (*entity.BankReconciliation, error) {
		return f.uc.CreateReconciliation(ctx, "", entity.BankReconciliationInput{CashAccountID: f.bank, StatementDate: &day,
			StatementBalance: rp(balance)})
	}
	_, err := f.uc.CreateReconciliation(ctx, "", entity.BankReconciliationInput{CashAccountID: f.till, StatementDate: &today})
	wantCode(t, err, apperror.ValidationFailed)
	r, err := start(today, 845000)
	if err != nil {
		t.Fatal(err)
	}
	_, err = start(today, 1)
	wantCode(t, err, apperror.ReconciliationDraftExists)

	entries, err := f.uc.ReconciliationEntries(ctx, r.ID, 1, 0)
	if err != nil || len(entries.Items) != 2 {
		t.Fatalf("entries = %v %+v", err, entries)
	}
	if r, err = f.uc.Tick(ctx, r.ID, entity.ReconciliationTickInput{All: true, Ticked: true}); err != nil {
		t.Fatal(err)
	}
	if r.TickedCount != 2 || !r.Difference().Equal(rp(-5000)) {
		t.Fatalf("ticked = %+v", r)
	}
	_, err = f.uc.Complete(ctx, "", r.ID)
	wantCode(t, err, apperror.ReconciliationUnbalanced)
	_, err = f.uc.VoidTransaction(ctx, "", expense.ID, "Salah")
	wantCode(t, err, apperror.EntryReconciled)

	charge := entity.ReconciliationAdjustInput{ClientID: "fee", Amount: rp(7000), Description: "Admin"}
	for range 2 { // Sent twice, booked once.
		if r, err = f.uc.Adjust(ctx, "", r.ID, charge); err != nil {
			t.Fatal(err)
		}
	}
	if r, err = f.uc.Adjust(ctx, "", r.ID, entity.ReconciliationAdjustInput{ClientID: "int", Income: true, Amount: rp(2000)}); err != nil {
		t.Fatal(err)
	}
	if r, err = f.uc.Complete(ctx, "", r.ID); err != nil || r.Status != entity.ReconciliationCompleted {
		t.Fatalf("complete = %v %+v", err, r)
	}
	f.wantBalance(f.bank, 845000)
	_, err = f.uc.Tick(ctx, r.ID, entity.ReconciliationTickInput{All: true})
	wantCode(t, err, apperror.DocumentNotDraft)

	// The next one opens where this one closed.
	f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.bank, Amount: rp(5000)})
	next, err := start(today, 850000)
	if err != nil || !next.OpeningBalance.Equal(rp(845000)) || next.TickedCount != 0 {
		t.Fatalf("next = %v %+v", err, next)
	}
	_, err = f.uc.Reopen(ctx, r.ID)
	wantCode(t, err, apperror.ReconciliationDraftExists)
	if next, err = f.uc.Tick(ctx, next.ID, entity.ReconciliationTickInput{All: true, Ticked: true}); err != nil || next.TickedCount != 1 {
		t.Fatalf("tick = %v %+v", err, next)
	}
	if _, err = f.uc.Complete(ctx, "", next.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.uc.Reopen(ctx, r.ID)
	wantCode(t, err, apperror.ReconciliationNotLatest)
	if _, err = f.uc.Reopen(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	if err = f.uc.DeleteReconciliation(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.uc.Reopen(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	// Dating the statement earlier drops the ticks that fall after it.
	before := today.AddDate(0, 0, -1)
	r, err = f.uc.UpdateReconciliation(ctx, r.ID, entity.BankReconciliationInput{StatementDate: &before, StatementBalance: rp(0)})
	if err != nil || r.TickedCount != 0 {
		t.Fatalf("update = %v %+v", err, r)
	}
}
