package ledger_test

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
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	repocash "sa-ecommerce/server/internal/repository/cash"
	repofinance "sa-ecommerce/server/internal/repository/finance"
	repoledger "sa-ecommerce/server/internal/repository/ledger"
	reposettings "sa-ecommerce/server/internal/repository/settings"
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

// These write documents by SQL and ask for their journals as the usecases do
// (container/journal_db_test.go has the usecases themselves).
//
// Triggers and SQL do half of the work, so these run on a real, throwaway
// database (see usecase/finance): TEST_DATABASE_URL=postgres://...

var ctx = context.Background()

type fixture struct {
	t                       *testing.T
	db                      *gorm.DB
	uc                      *ledger.Usecase
	cash                    *cash.Usecase
	fin                     *finance.Usecase
	settings                *reposettings.Repository
	journals                *ledger.Posting
	variant, unit, store    string
	bank, till, channel, sp string
}

func rp(n int64) decimal.Decimal { return decimal.NewFromInt(n) }

func setClock(t *testing.T, day string) {
	t.Helper()
	at, err := time.Parse("2006-01-02 15:04 -07", day+" 10:00 +07")
	if err != nil {
		t.Fatal(err)
	}
	clock.Set(func() time.Time { return at })
}

func date(s string) *time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return &d
}

var template string // a migrated database every test copies

func TestMain(m *testing.M) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		os.Exit(m.Run())
	}
	template = "ledger_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
	code, err := func() (int, error) {
		root, err := sql.Open("pgx", dsn)
		if err != nil {
			return 1, err
		}
		defer root.Close()
		if _, err := root.Exec("CREATE DATABASE " + template); err != nil {
			return 1, err
		}
		defer func() { _, _ = root.Exec("DROP DATABASE " + template + " WITH (FORCE)") }()
		db, err := sql.Open("pgx", database(dsn, template))
		if err != nil {
			return 1, err
		}
		mig := migration.NewMigrator(db)
		migration.RegisterAll(mig)
		err = mig.Up()
		_ = db.Close()
		if err != nil {
			return 1, err
		}
		return m.Run(), nil
	}()
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}

func database(dsn, name string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		panic(err)
	}
	u.Path = "/" + name
	return u.String()
}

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
	name := "ledger_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
	if _, err := root.Exec("CREATE DATABASE " + name + " TEMPLATE " + template); err != nil {
		t.Fatal(err)
	}
	db, err := driver.NewPostgresDB(database(dsn, name), "silent")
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
	setClock(t, "2027-01-05")
	t.Cleanup(func() { clock.Set(nil) })

	tm, numbers := usecase.NewTransactionManager(db), numbering.New(repostock.NewNumbering())
	cashRepo, settings := repocash.NewRepository(db), reposettings.NewRepository(db)
	journals := ledger.NewPosting(repoledger.NewRepository(db))
	engine := cashengine.New(cashRepo, journals)
	f := &fixture{t: t, db: db, settings: settings, journals: journals, cash: cash.NewUsecase(cashRepo, engine, tm),
		uc:      ledger.NewUsecase(repoledger.NewRepository(db), settings, numbers, tm),
		fin:     finance.NewUsecase(finance.Deps{Repo: repofinance.NewRepository(db), Cash: cashRepo, Ledger: repoledger.NewRepository(db), CashBook: engine, Numbers: numbers, Journals: journals, TM: tm}),
		variant: utils.NewID(), channel: utils.NewID(), sp: utils.NewID()}
	engine.CheckOpen = f.uc.CheckOpen
	f.get(&f.unit, "SELECT id FROM units_of_measure WHERE code = 'PCS'")
	f.get(&f.store, "SELECT id FROM warehouses WHERE is_online")
	category, product := utils.NewID(), utils.NewID()
	f.exec("INSERT INTO categories (id, name, slug) VALUES (?, 'Dapur', 'dapur')", category)
	f.exec("INSERT INTO products (id, name, slug, category_id) VALUES (?, 'Panci', 'panci', ?)", product, category)
	f.exec(`INSERT INTO product_variants (id, product_id, sku, options, price, weight_gram, uom_id)
		VALUES (?, ?, 'A', '{}', 50000, 1, ?)`, f.variant, product, f.unit)
	f.exec("INSERT INTO suppliers (id, code, name) VALUES (?, 'S1', 'Pemasok')", f.sp)
	f.exec("INSERT INTO payment_channels (id, provider, method, label) VALUES (?, 'doku', 'VA', 'VA (Doku)')", f.channel)
	f.till, f.bank = f.account("LACI", entity.CashTypeCash, 100000), f.account("BCA", entity.CashTypeBank, 1000000)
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

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if err := f.db.Exec(q, args...).Error; err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) get(dst any, q string, args ...any) {
	f.t.Helper()
	if err := f.db.Raw(q, args...).Row().Scan(dst); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var ae *apperror.AppError
	if !errors.As(err, &ae) || ae.BizCode != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
}

// sync runs the worker until nothing waits and nothing failed.
func (f *fixture) sync() {
	f.t.Helper()
	for {
		_, more, err := f.uc.Sync(ctx)
		f.must(err)
		if !more {
			break
		}
	}
	s, err := f.uc.State(ctx)
	f.must(err)
	if len(s.Failures) > 0 {
		f.t.Fatalf("failures: %+v", s.Failures)
	}
}

func (f *fixture) start() {
	f.t.Helper()
	today := clock.Today()
	_, err := f.uc.SetStart(ctx, &today)
	f.must(err)
}

// balances are every account's balance by system key, code or cash account name.
func (f *fixture) balances() map[string]decimal.Decimal {
	f.t.Helper()
	list, err := f.uc.Accounts(ctx)
	f.must(err)
	out := map[string]decimal.Decimal{}
	for _, a := range list {
		if a.SystemKey != nil {
			out[*a.SystemKey] = a.Balance()
		}
		out[a.Code], out[a.Name] = a.Balance(), a.Balance()
	}
	return out
}

func (f *fixture) want(want map[string]int64) {
	f.t.Helper()
	got := f.balances()
	for k, v := range want {
		if b, ok := got[k]; !ok || !b.Equal(rp(v)) {
			f.t.Errorf("%s = %s, want %d", k, b, v)
		}
	}
	f.checkBooks()
}

// checkBooks: the ledger equals the books it summarises, and the statements add up.
func (f *fixture) checkBooks() {
	f.t.Helper()
	var bad int
	f.get(&bad, `SELECT count(*) FROM cash_accounts a JOIN ledger_links l ON l.kind = 'cash_account' AND l.ref_id = a.id
		WHERE a.balance <> (SELECT COALESCE(sum(debit - credit), 0) FROM ledger_daily WHERE account_id = l.account_id)`)
	if bad > 0 {
		f.t.Errorf("%d cash accounts differ from the ledger", bad)
	}
	f.get(&bad, `SELECT count(*) FROM (SELECT account_id, entry_date, sum(debit) AS d, sum(credit) AS c FROM ledger_lines GROUP BY 1, 2) l
		FULL JOIN (SELECT account_id, day, sum(debit) AS debit, sum(credit) AS credit FROM ledger_daily GROUP BY 1, 2) t ON t.account_id = l.account_id AND t.day = l.entry_date WHERE (l.d, l.c) IS DISTINCT FROM (t.debit, t.credit)`)
	if bad > 0 {
		f.t.Errorf("%d daily totals differ from their lines", bad)
	}
	bs, err := f.uc.BalanceSheet(ctx, nil)
	f.must(err)
	if !bs.TotalAssets.Equal(bs.TotalLiabilities.Add(bs.TotalEquity)) {
		f.t.Errorf("balance sheet: %s <> %s + %s", bs.TotalAssets, bs.TotalLiabilities, bs.TotalEquity)
	}
	tb, err := f.uc.TrialBalance(ctx, nil, nil)
	f.must(err)
	if !tb.OpeningDebit.Equal(tb.OpeningCredit) || !tb.Debit.Equal(tb.Credit) || !tb.ClosingDebit.Equal(tb.ClosingCredit) {
		f.t.Errorf("trial balance: %+v", tb)
	}
	f.checkBranches()
	cf, err := f.uc.CashFlow(ctx, nil, nil)
	f.must(err)
	var cash decimal.Decimal
	f.get(&cash, "SELECT sum(balance) FROM cash_accounts")
	if !cf.Closing.Equal(cash) || !cf.Opening.Add(cf.Net).Equal(cf.Closing) {
		f.t.Errorf("cash flow: %s + %s = %s, cash %s", cf.Opening, cf.Net, cf.Closing, cash)
	}
}

// checkBranches: the branches and what belongs to none add up to everyone's profit.
func (f *fixture) checkBranches() {
	f.t.Helper()
	to := clock.Today()
	from := to.AddDate(-1, 0, 1)
	all, err := f.uc.IncomeStatement(ctx, &from, &to, "")
	f.must(err)
	ids := []string{}
	f.must(f.db.Raw("SELECT id FROM branches").Scan(&ids).Error)
	sum := map[string]decimal.Decimal{}
	for i, id := range append(ids, string(entity.ProfitOfCompany)) {
		one, err := f.uc.IncomeStatement(ctx, &from, &to, entity.ProfitOf(id))
		f.must(err)
		sum["net"], sum["gross"] = sum["net"].Add(one.NetProfit), sum["gross"].Add(one.GrossProfit)
		for _, b := range all.Branches {
			if (b.BranchID != nil && *b.BranchID == id || b.BranchID == nil && i == len(ids)) &&
				(!b.NetProfit.Equal(one.NetProfit) || !b.NetSales.Equal(one.NetSales) || !b.Operating.Equal(one.Operating)) {
				f.t.Errorf("branch %q: %+v, its own statement %s net, %s sales", b.BranchName, b, one.NetProfit, one.NetSales)
			}
		}
	}
	if !sum["net"].Equal(all.NetProfit) || !sum["gross"].Equal(all.GrossProfit) {
		f.t.Errorf("branches earn %s (gross %s), everyone %s (%s)", sum["net"], sum["gross"], all.NetProfit, all.GrossProfit)
	}
	if (len(ids) > 1) != (len(all.Branches) >= len(ids)) {
		f.t.Errorf("%d branches in the statement of %d", len(all.Branches), len(ids))
	}
}

// --- documents ------------------------------------------------------------------------

func (f *fixture) move(db *gorm.DB, kind, ref, refID string, line any, qty, cost int64) {
	f.t.Helper()
	id := utils.NewID()
	f.must(db.Exec(`INSERT INTO stock_movements (id, occurred_at, business_date, movement_type, reference_type, reference_id,
		reference_number, reference_line_id, variant_id, warehouse_id, qty, uom_id, factor, qty_base, total_cost, balance_after)
		VALUES (?, now(), ?, ?, ?, ?, 'DOC', ?, ?, ?, ?, ?, 1, ?, ?, 0)`,
		id, clock.Today(), kind, ref, refID, line, f.variant, f.store, qty, f.unit, qty, cost).Error)
	f.must(f.journals.PostMovement(ctx, db, &entity.Movement{ID: id, ReferenceType: ref, ReferenceID: refID, TotalCost: rp(cost)}))
}

type order struct{ id, payment string }

func (f *fixture) order(goods, discount, shipping int64) order {
	f.t.Helper()
	o := order{id: utils.NewID(), payment: utils.NewID()}
	total := goods - discount + shipping
	f.exec(testsql.Checkout+`INSERT INTO orders (id, order_no, status, contact_name, email, phone, courier_code, courier_name, courier_service,
		service_name, subtotal, discount, shipping_cost, total, total_weight_gram, checkout_id, branch_id, expires_at)
		VALUES (?, ?, 'PENDING_PAYMENT', 'Siti', 'a@b.c', '1', 'x', 'x', 'x', 'x', ?, ?, ?, ?, 1, `+testsql.OrderKeys+`, now())`,
		o.id, "SA-"+o.id[24:], goods, discount, shipping, total)
	f.exec(testsql.Payment("id, provider, invoice_no, amount, status, expires_at", "?, 'doku', ?, ?, 'pending', now()"),
		o.id, o.payment, o.id, total, o.id)
	return o
}

// pay is the payment, the stock issue and the channel in one transaction.
func (f *fixture) pay(o order, cost int64) {
	f.t.Helper()
	f.must(f.db.Transaction(func(tx *gorm.DB) error {
		f.must(tx.Exec("UPDATE payments SET status = 'paid', paid_at = ? WHERE id = ?", clock.Now(), o.payment).Error)
		f.must(f.journals.Post(ctx, tx, entity.LedgerOrderPayment, o.payment))
		// Two batches: two movements, one journal.
		f.move(tx, "issue", "order", o.id, nil, -1, -cost/2)
		f.move(tx, "issue", "order", o.id, nil, -1, -(cost - cost/2))
		f.must(tx.Exec("UPDATE orders SET status = 'PAID', paid_at = ? WHERE id = ?", clock.Now(), o.id).Error)
		return tx.Exec("UPDATE payments SET channel_id = ?, requires_clearing = true, paid_date = ? WHERE id = ?",
			f.channel, clock.Today(), o.payment).Error
	}))
}

func (f *fixture) post(source, id string) {
	f.t.Helper()
	f.must(f.journals.Post(ctx, f.db, source, id))
}

func (f *fixture) deliver(o order) {
	f.exec("UPDATE orders SET status = 'DELIVERED', delivered_at = ? WHERE id = ?", clock.Now(), o.id)
	f.post(entity.LedgerOrderDelivered, o.id)
}

func (f *fixture) refund(o order, amount int64) {
	f.t.Helper()
	id := utils.NewID()
	f.exec(`INSERT INTO order_refunds (id, order_id, payment_id, channel_id, amount, via, refund_date, created_at)
		VALUES (?, ?, ?, ?, ?, 'gateway', ?, ?)`, id, o.id, o.payment, f.channel, amount, clock.Today(), clock.Now())
	f.post(entity.LedgerOrderRefund, id)
}

func (f *fixture) record(in entity.CashTransactionInput) *entity.CashTransaction {
	f.t.Helper()
	in.ClientID = utils.NewID()
	tx, err := f.fin.CreateTransaction(ctx, "", in)
	f.must(err)
	return tx
}

func (f *fixture) category(key string) *string {
	var id string
	f.get(&id, "SELECT id FROM expense_categories WHERE system_key = ?", key)
	return &id
}

// --- tests --------------------------------------------------------------------------------

func TestOpeningBalanceCoversEarlierDocuments(t *testing.T) {
	f := setup(t)
	done, open := f.order(50000, 0, 10000), f.order(30000, 0, 0)
	f.pay(done, 20000)
	f.deliver(done)
	f.pay(open, 12000)
	f.exec(`INSERT INTO stock_balances (id, variant_id, warehouse_id, qty_on_hand, avg_cost) VALUES (?, ?, ?, 10, 2500)`, utils.NewID(), f.variant, f.store)
	f.exec(`INSERT INTO purchases (id, supplier_id, warehouse_id, business_date, status, payment_type, due_date, subtotal_amount,
		total_amount, paid_amount) VALUES (?, ?, ?, '2027-01-02', 'posted', 'credit', '2027-02-02', 80000, 80000, 30000)`, utils.NewID(), f.sp, f.store)

	// Off or not there yet: the queue is only emptied.
	f.sync()
	_, err := f.uc.SetStart(ctx, date("2026-01-01"))
	wantCode(t, err, apperror.ValidationFailed)
	_, err = f.uc.SetStart(ctx, date("2027-01-06"))
	f.must(err)
	f.sync()
	_, err = f.uc.CreateJournal(ctx, "", entity.JournalInput{ClientID: "x", Description: "x", Lines: make([]entity.JournalLine, 0)})
	wantCode(t, err, apperror.ValidationFailed)
	var n int
	if f.get(&n, "SELECT count(*) FROM ledger_journals"); n != 0 {
		t.Fatalf("%d journals before the start", n)
	}

	setClock(t, "2027-01-06")
	f.sync()
	f.want(map[string]int64{"LACI": 100000, "BCA": 1000000, "clearing": 90000, "inventory": 25000, "goods_in_progress": 12000,
		"payable": 50000, "customer_deposits": 30000, "courier_payable": 10000, "opening_equity": 1137000, "sales": 0})
	_, err = f.uc.SetStart(ctx, nil)
	wantCode(t, err, apperror.LedgerStarted)

	// What comes after carries on from it.
	f.deliver(open)
	f.sync()
	f.want(map[string]int64{"goods_in_progress": 0, "customer_deposits": 0, "sales": 30000, "cogs": 12000, "clearing": 90000})
}

func TestOrders(t *testing.T) {
	f := setup(t)
	f.start()
	a, b, c := f.order(100000, 10000, 15000), f.order(40000, 0, 0), f.order(20000, 0, 0)
	f.pay(a, 60001)
	f.pay(b, 20000)
	f.pay(c, 8000)
	f.sync()
	f.want(map[string]int64{"clearing": 165000, "customer_deposits": 165000, "goods_in_progress": 88001, "inventory": -88001, "sales": 0})
	var n int
	if f.get(&n, "SELECT count(*) FROM ledger_journals WHERE source = 'order_stock'"); n != 3 {
		t.Errorf("%d stock journals, want one per order", n)
	}

	f.deliver(a)
	// b goes back on the shelf, c does not; both are refunded, b at the gateway.
	f.must(f.db.Transaction(func(tx *gorm.DB) error {
		f.must(tx.Exec("UPDATE orders SET status = 'CANCELLED', cancelled_at = ? WHERE id = ?", clock.Now(), b.id).Error)
		f.must(f.journals.Post(ctx, tx, entity.LedgerOrderCancelled, b.id))
		f.move(tx, "reversal", "order", b.id, nil, 2, 20000)
		return nil
	}))
	f.exec("UPDATE orders SET status = 'CANCELLED', cancelled_at = ? WHERE id = ?", clock.Now(), c.id)
	f.post(entity.LedgerOrderCancelled, c.id)
	back := utils.NewID()
	f.exec(`INSERT INTO order_refunds (id, order_id, payment_id, channel_id, via, amount, refund_date) VALUES (?, ?, ?, ?, 'gateway', 40000, ?)`,
		back, b.id, b.payment, f.channel, clock.Today())
	f.post(entity.LedgerOrderRefund, back)
	o := &entity.Order{ID: c.id, OrderNo: "SA-C", Status: entity.OrderCancelled, Total: rp(20000)}
	f.must(f.db.Transaction(func(tx *gorm.DB) error {
		_, err := f.fin.Refund(ctx, tx, "", o, entity.OrderRefundInput{Via: entity.RefundAccount, CashAccountID: f.bank})
		return err
	}))
	f.sync()
	f.want(map[string]int64{"clearing": 125000, "customer_deposits": 0, "goods_in_progress": 0, "inventory": -68001,
		"sales": 100000, "sales_discount": -10000, "shipping_income": 15000, "cogs": 60001, "inventory_write_off": 8000, "BCA": 980000,
		"Ongkos Kirim ke Kurir": 15000, "courier_payable": 15000})

	// The payout keeps its fee; cancelling it brings the debt back.
	s, err := f.fin.CreateSettlement(ctx, "", entity.ClearingSettlementInput{ClientID: "p1", CashAccountID: f.bank, Fee: rp(4000),
		PaymentIDs: []string{a.payment}})
	f.must(err)
	f.sync()
	f.want(map[string]int64{"clearing": 20000, "BCA": 1081000, "Biaya Payment Gateway (MDR)": 4000})
	_, err = f.fin.CancelSettlement(ctx, "", s.ID, "salah")
	f.must(err)
	f.sync()
	f.want(map[string]int64{"clearing": 125000, "BCA": 980000, "Biaya Payment Gateway (MDR)": 0})

	is, err := f.uc.IncomeStatement(ctx, nil, nil, "")
	f.must(err)
	if !is.NetSales.Equal(rp(105000)) || !is.GrossProfit.Equal(rp(44999)) || !is.NetProfit.Equal(rp(21999)) {
		t.Errorf("income statement: %+v", is)
	}
}

// The courier's charge is a cost when the order is completed; its bill pays that debt.
func TestCourierCost(t *testing.T) {
	f := setup(t)
	f.start()
	quoted, booked, own := f.order(50000, 0, 15000), f.order(50000, 0, 15000), f.order(50000, 0, 10000)
	f.exec(`INSERT INTO shipment_bookings (id, order_id, provider, reference, status, price) VALUES (?, ?, 'x', 'a', 'cancelled', 99000), (?, ?, 'x', 'b', 'delivered', 12000)`,
		utils.NewID(), booked.id, utils.NewID(), booked.id)
	f.exec("UPDATE orders SET courier_code = 'store' WHERE id = ?", own.id)
	for _, o := range []order{quoted, booked, own} {
		f.pay(o, 20000)
		f.deliver(o)
	}
	bill := f.record(entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.bank, Amount: rp(20000), ExpenseCategoryID: f.category("courier")})
	f.sync()
	f.want(map[string]int64{"Ongkos Kirim ke Kurir": 27000, "courier_payable": 7000, "BCA": 980000})
	_, err := f.fin.VoidTransaction(ctx, "", bill.ID, "salah")
	f.must(err)
	f.sync()
	f.want(map[string]int64{"Ongkos Kirim ke Kurir": 27000, "courier_payable": 27000, "BCA": 1000000})
}

// Free shipping is the store's gift: the courier still charges the full rate.
func TestCourierCostOfFreeShipping(t *testing.T) {
	f := setup(t)
	f.start()
	free, booked := f.order(50000, 0, 0), f.order(50000, 0, 5000)
	promo := utils.NewID()
	f.exec(`INSERT INTO promotions (id, kind, name, starts_at, audience, scope, reward) VALUES (?, 'auto', 'Gratis ongkir', now(), 'everyone', 'all', 'free_shipping')`, promo)
	for _, o := range []order{free, booked} {
		f.exec("INSERT INTO order_promotions (id, order_id, promotion_id, name, shipping_discount) VALUES (?, ?, ?, 'Gratis ongkir', 15000)", utils.NewID(), o.id, promo)
	}
	f.exec("INSERT INTO shipment_bookings (id, order_id, provider, reference, status, price) VALUES (?, ?, 'x', 'a', 'delivered', 18000)", utils.NewID(), booked.id)
	for _, o := range []order{free, booked} {
		f.pay(o, 20000)
		f.deliver(o)
	}
	f.sync()
	f.want(map[string]int64{"shipping_income": 5000, "Ongkos Kirim ke Kurir": 33000, "courier_payable": 33000})
}

// Goods sent to another branch become its stock at cost; within one branch
// nothing is booked. Starting later writes the same journal.
func TestStockTransfers(t *testing.T) {
	scenario := func(f *fixture) {
		branchID, far, near := utils.NewID(), utils.NewID(), utils.NewID()
		f.exec("INSERT INTO branches (id, code, name, city, is_active) VALUES (?, 'JKT', 'Jakarta', 'Jakarta', true)", branchID)
		f.exec("INSERT INTO warehouses (id, code, name, branch_id) VALUES (?, 'JKT', 'Gudang Jakarta', ?)", far, branchID)
		f.exec("INSERT INTO warehouses (id, code, name, branch_id) SELECT ?, 'DEKAT', 'Gudang Dekat', branch_id FROM warehouses WHERE id = ?", near, f.store)
		send := func(to string, cost, in int64) {
			id := utils.NewID()
			f.exec("INSERT INTO stock_transfers (id, source_warehouse_id, dest_warehouse_id, business_date) VALUES (?, ?, ?, ?)", id, f.store, to, clock.Today())
			from := f.store
			f.must(f.db.Transaction(func(tx *gorm.DB) error {
				f.move(tx, "transfer_out", "stock_transfer", id, nil, -2, -cost)
				f.store = to
				f.move(tx, "transfer_in", "stock_transfer", id, nil, 2, in)
				f.store = from
				f.must(tx.Exec("UPDATE stock_transfers SET status = 'posted', number = ?, posted_at = ? WHERE id = ?", id, clock.Now(), id).Error)
				if to == near {
					return nil
				}
				return f.journals.Post(ctx, tx, entity.LedgerStockTransfer, id)
			}))
		}
		send(far, 30001, 30002) // rounded per FIFO layer
		send(near, 7000, 7000)
	}
	check := func(f *fixture, inventory int64) {
		t.Helper()
		f.want(map[string]int64{"inventory": inventory, "purchase_difference": -1})
		var got string
		f.get(&got, `SELECT string_agg(b.name || ' ' || CAST(l.debit - l.credit AS bigint), '|' ORDER BY b.name)
			FROM ledger_journals j JOIN ledger_lines l ON l.journal_id = j.id LEFT JOIN branches b ON b.id = l.branch_id WHERE j.source = 'stock_transfer'
			AND l.account_id = (SELECT id FROM ledger_accounts WHERE system_key = 'inventory')`)
		if want := "Jakarta 30002|Pusat -30001"; got != want {
			t.Errorf("inventory by branch = %q, want %q", got, want)
		}
	}
	live := setup(t)
	live.start()
	scenario(live)
	live.sync()
	check(live, 1)

	past := setup(t)
	scenario(past)
	setClock(t, "2027-01-10")
	_, err := past.uc.SetStart(ctx, date("2027-01-05"))
	past.must(err)
	past.sync()
	check(past, 0) // the opening balance squares it with the stock book, empty here
}

// Money for an asset, a loan or VAT touches no cost or income.
func TestCashToAccounts(t *testing.T) {
	f := setup(t)
	f.start()
	in := func(kind entity.CashTxType, account string, amount int64) entity.CashTransactionInput {
		id := f.id(account)
		return entity.CashTransactionInput{ClientID: utils.NewID(), Type: kind, CashAccountID: f.bank, Amount: rp(amount), LedgerAccountID: &id}
	}
	loan := f.record(in(entity.CashTxAccountIn, "2-1401", 500000))
	if loan.LedgerAccount != "Pinjaman Bank" || loan.LedgerAccountID == nil {
		t.Errorf("the transaction does not name its account: %+v", loan)
	}
	f.record(in(entity.CashTxAccountOut, "1-1501", 300000))
	f.record(in(entity.CashTxAccountOut, "output_vat", 20000))
	paid := f.record(in(entity.CashTxAccountOut, "2-1401", 40000))
	_, err := f.fin.VoidTransaction(ctx, "", paid.ID, "salah")
	f.must(err)
	f.sync()
	f.want(map[string]int64{"2-1401": 500000, "1-1501": 300000, "output_vat": -20000, "BCA": 1180000})
	is, err := f.uc.IncomeStatement(ctx, nil, nil, "")
	f.must(err)
	cf, err := f.uc.CashFlow(ctx, nil, nil)
	f.must(err)
	if !is.NetProfit.IsZero() || !cf.Investing.Total.Equal(rp(-300000)) || !cf.Financing.Total.Equal(rp(500000)) || !cf.Operating.Total.Equal(rp(-20000)) {
		t.Errorf("profit %s, cash flow %+v", is.NetProfit, cf)
	}

	// Accounts another book keeps, costs, equity and the couriers' debt are refused.
	for _, a := range []string{"inventory", "payable", "clearing", "sales", "capital", "6-1006", "courier_payable"} {
		_, err := f.fin.CreateTransaction(ctx, "", in(entity.CashTxAccountOut, a, 1000))
		wantCode(t, err, apperror.ValidationFailed)
	}
	none := in(entity.CashTxAccountIn, "2-1401", 1000)
	none.LedgerAccountID = nil
	_, err = f.fin.CreateTransaction(ctx, "", none)
	wantCode(t, err, apperror.ValidationFailed)
	list, err := f.fin.TransactionAccounts(ctx)
	f.must(err)
	for _, a := range list {
		if !a.ForCash() {
			t.Errorf("%s is offered but refused", a.Code)
		}
	}
	if len(list) == 0 {
		t.Error("no accounts offered")
	}
}

func TestVATStore(t *testing.T) {
	f := setup(t)
	tax := entity.DefaultTaxSettings()
	tax.TaxEnabled, tax.PurchaseTaxRate = true, rp(11)
	f.must(f.settings.Put(ctx, entity.SettingTax, tax))
	f.start()
	o := f.order(111000, 0, 5000)
	f.pay(o, 50000)
	f.deliver(o)
	f.sync()
	f.want(map[string]int64{"sales": 100000, "output_vat": 11000, "shipping_income": 5000, "cogs": 50000})

	// Once delivered, a refund takes back the sale and its VAT.
	f.refund(o, 22200)
	f.sync()
	f.want(map[string]int64{"sales": 80000, "output_vat": 8800, "customer_deposits": 0, "clearing": 93800})
}

// What was paid twice is a deposit still, whatever the order's status.
func TestRefundAfterDelivery(t *testing.T) {
	f := setup(t)
	f.start()
	o := f.order(50000, 0, 0)
	f.pay(o, 20000)
	f.deliver(o)
	f.exec("UPDATE payments SET amount = 60000 WHERE id = ?", o.payment)
	f.exec("UPDATE payment_orders SET amount = 60000 WHERE payment_id = ?", o.payment)
	f.sync()
	f.want(map[string]int64{"customer_deposits": 10000, "sales": 50000})
	f.refund(o, 7000)
	f.refund(o, 8000)
	f.sync()
	f.want(map[string]int64{"customer_deposits": 0, "sales": 45000, "clearing": 45000})
}

func TestPurchasesAndStock(t *testing.T) {
	f := setup(t)
	f.start()
	id := utils.NewID()
	f.exec(`INSERT INTO purchases (id, supplier_id, warehouse_id, business_date, status, payment_type, due_date, subtotal_amount,
		total_amount, tax_amount, tax_enabled, tax_mode) VALUES (?, ?, ?, '2027-01-05', 'draft', 'credit', '2027-02-02', 100000, 111000, 11000, true, 'excluded')`,
		id, f.sp, f.store)
	f.sync()
	f.want(map[string]int64{"payable": 0})
	f.must(f.db.Transaction(func(tx *gorm.DB) error {
		f.move(tx, "receipt", "purchase", id, nil, 3, 99999)
		f.must(tx.Exec("UPDATE purchases SET status = 'posted', number = 'PB-1' WHERE id = ?", id).Error)
		return f.journals.Post(ctx, tx, entity.LedgerPurchase, id)
	}))
	f.sync()
	f.want(map[string]int64{"payable": 111000, "input_vat": 11000, "inventory": 99999, "purchase_difference": 1})

	ret := func(settlement string, total, cost int64, account any) {
		r := utils.NewID()
		f.must(f.db.Transaction(func(tx *gorm.DB) error {
			f.move(tx, "return_out", "purchase_return", r, nil, -1, -cost)
			f.must(tx.Exec(`INSERT INTO purchase_returns (id, number, supplier_id, warehouse_id, business_date, settlement,
				refund_cash_account_id, total_amount, cogs_amount, status) VALUES (?, ?, ?, ?, '2027-01-05', ?, ?, ?, ?, 'posted')`,
				r, r, f.sp, f.store, settlement, account, total, cost).Error)
			return f.journals.Post(ctx, tx, entity.LedgerPurchaseReturn, r)
		}))
	}
	ret("reduce_debt", 11000, 10000, nil)
	ret("replacement", 5000, 4000, nil)
	// The debt a return pays has no money and no journal of its own.
	f.exec(`INSERT INTO supplier_payments (id, client_id, number, supplier_id, business_date, method, amount, status)
		VALUES (?, 'r', 'R', ?, '2027-01-05', 'return', 11000, 'posted')`, utils.NewID(), f.sp)
	f.sync()
	f.want(map[string]int64{"payable": 100000, "inventory": 85999, "purchase_difference": 3001})

	f.must(f.db.Transaction(func(tx *gorm.DB) error {
		f.move(tx, "reversal", "purchase", id, nil, -3, -99999)
		f.must(tx.Exec("UPDATE purchases SET status = 'voided', voided_at = now() WHERE id = ?", id).Error)
		return f.journals.Reverse(ctx, tx, entity.LedgerPurchase, id)
	}))
	f.sync()
	f.want(map[string]int64{"payable": -11000, "input_vat": 0, "inventory": -14000, "purchase_difference": 3000})

	adj := utils.NewID()
	f.exec("INSERT INTO stock_adjustments (id, warehouse_id, business_date, status) VALUES (?, ?, '2027-01-05', 'posted')", adj, f.store)
	f.must(f.db.Transaction(func(tx *gorm.DB) error {
		for i, l := range []struct {
			reason    string
			qty, cost int64
		}{{"opening", 5, 50000}, {"found", 1, 7000}, {"loss", -1, -3000}, {"damage", -1, -2000}, {"expiry", -1, -1000}} {
			line := utils.NewID()
			f.must(tx.Exec(`INSERT INTO stock_adjustment_lines (id, stock_adjustment_id, line_number, variant_id, uom_id, factor, reason, qty)
				VALUES (?, ?, ?, ?, ?, 1, ?, ?)`, line, adj, i+1, f.variant, f.unit, l.reason, max(l.qty, -l.qty)).Error)
			f.move(tx, "adjustment", "stock_adjustment", adj, line, l.qty, l.cost)
		}
		op := utils.NewID()
		f.move(tx, "adjustment", "stock_opname", op, nil, 1, 500)
		f.move(tx, "adjustment", "stock_opname", op, nil, -1, -800)
		return nil
	}))
	f.sync()
	f.want(map[string]int64{"inventory": 36700, "opening_equity": 1150000, "inventory_gain": 7500, "inventory_loss": 3800, "inventory_write_off": 3000})
}

func TestCashTransactions(t *testing.T) {
	f := setup(t)
	f.start()
	rent := f.record(entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.bank, Amount: rp(200000), ExpenseCategoryID: f.category("rent")})
	f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.till, Amount: rp(5000)})
	f.record(entity.CashTransactionInput{Type: entity.CashTxCapitalIn, CashAccountID: f.bank, Amount: rp(500000)})
	f.record(entity.CashTransactionInput{Type: entity.CashTxOwnerDraw, CashAccountID: f.bank, Amount: rp(50000)})
	f.record(entity.CashTransactionInput{Type: entity.CashTxTransfer, CashAccountID: f.bank, ToCashAccountID: &f.till, Amount: rp(10000)})
	counted := rp(112000)
	f.record(entity.CashTransactionInput{Type: entity.CashTxAdjustment, CashAccountID: f.till, CountedBalance: &counted, Description: "hitung"})
	f.account("DANA", entity.CashTypeEwallet, 25000)
	f.sync()
	f.want(map[string]int64{"BCA": 1240000, "LACI": 112000, "DANA": 25000, "Sewa": 200000, "other_income": 5000, "capital": 500000,
		"owner_draw": -50000, "cash_difference": 3000, "opening_equity": 1125000})

	// The category moves to an asset account; the void still undoes the first booking.
	var equipment string
	f.get(&equipment, "SELECT id FROM ledger_accounts WHERE code = '1-1501'")
	_, err := f.uc.SaveLink(ctx, entity.LedgerLink{Kind: entity.LinkExpenseCategory, RefID: *f.category("rent"), AccountID: equipment})
	f.must(err)
	f.record(entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.bank, Amount: rp(70000), ExpenseCategoryID: f.category("rent")})
	_, err = f.fin.VoidTransaction(ctx, "", rent.ID, "salah")
	f.must(err)
	f.sync()
	f.want(map[string]int64{"Sewa": 0, "1-1501": 70000, "BCA": 1370000})
	cf, err := f.uc.CashFlow(ctx, nil, nil)
	f.must(err)
	if !cf.Investing.Total.Equal(rp(-70000)) || !cf.Financing.Total.Equal(rp(475000)) || !cf.Opening.Equal(rp(1100000)) {
		t.Errorf("cash flow: %+v", cf)
	}
}

func (f *fixture) id(code string) string {
	var id string
	f.get(&id, "SELECT id FROM ledger_accounts WHERE code = ? OR system_key = ?", code, code)
	return id
}

func (f *fixture) manual(day string, debit, credit string, amount int64) (*entity.Journal, error) {
	return f.uc.CreateJournal(ctx, "", entity.JournalInput{ClientID: utils.NewID(), EntryDate: date(day), Description: "uji",
		Lines: []entity.JournalLine{{AccountID: f.id(debit), Debit: rp(amount)}, {AccountID: f.id(credit), Credit: rp(amount)}}})
}

func TestManualJournals(t *testing.T) {
	f := setup(t)
	_, err := f.manual("2027-01-05", "6-1006", "1-1509", 1000)
	wantCode(t, err, apperror.LedgerNotStarted)
	f.start()
	setClock(t, "2027-01-20")

	j, err := f.manual("2027-01-10", "6-1006", "1-1509", 1000)
	f.must(err)
	if j.Number != "JU-2027-00002" || len(j.Lines) != 2 || !j.Total.Equal(rp(1000)) {
		t.Errorf("journal = %+v", j)
	}
	again, err := f.uc.CreateJournal(ctx, "", entity.JournalInput{ClientID: *j.ClientID})
	if f.must(err); again.ID != j.ID {
		t.Error("a resend posted twice")
	}
	for name, c := range map[string]struct {
		day, debit, credit, code string
	}{
		"before the start": {"2027-01-04", "6-1006", "1-1509", apperror.ValidationFailed},
		"in the future":    {"2027-01-21", "6-1006", "1-1509", apperror.ValidationFailed},
		"inventory":        {"2027-01-10", "inventory", "1-1509", apperror.LedgerAccountControlled},
		"a cash account":   {"2027-01-10", "1-1101", "1-1509", apperror.LedgerAccountControlled},
	} {
		t.Log(name)
		_, err := f.manual(c.day, c.debit, c.credit, 5)
		wantCode(t, err, c.code)
	}
	_, err = f.uc.CreateJournal(ctx, "", entity.JournalInput{ClientID: "u", Description: "u", Lines: []entity.JournalLine{
		{AccountID: f.id("6-1006"), Debit: rp(5)}, {AccountID: f.id("1-1509"), Credit: rp(4)}}})
	wantCode(t, err, apperror.LedgerUnbalanced)

	back, err := f.uc.ReverseJournal(ctx, "", j.ID, "salah")
	f.must(err)
	if back.ReversesNumber != j.Number || !back.EntryDate.Equal(clock.Today()) {
		t.Errorf("reversal = %+v", back)
	}
	_, err = f.uc.ReverseJournal(ctx, "", j.ID, "lagi")
	wantCode(t, err, apperror.LedgerAlreadyReversed)
	_, err = f.uc.ReverseJournal(ctx, "", back.ID, "lagi")
	wantCode(t, err, apperror.LedgerJournalAutomatic)
	f.want(map[string]int64{"6-1006": 0, "1-1509": 0})

	// The database keeps the rules on its own too.
	for _, q := range []string{"DELETE FROM ledger_lines", "UPDATE ledger_journals SET description = 'x'",
		"INSERT INTO ledger_lines (journal_id, account_id, entry_date, debit) SELECT id, '" + f.id("6-1006") + "', entry_date, 5 FROM ledger_journals LIMIT 1"} {
		if f.db.Exec(q).Error == nil {
			t.Errorf("allowed: %s", q)
		}
	}
}

func TestAccountLedgerPages(t *testing.T) {
	f := setup(t)
	f.start()
	setClock(t, "2027-01-20")
	for i := int64(1); i <= 5; i++ {
		_, err := f.manual("2027-01-1"+string(rune('0'+i)), "6-1006", "1-1509", i)
		f.must(err)
	}
	var got []string
	for page := 1; page <= 3; page++ {
		l, err := f.uc.AccountLedger(ctx, f.id("6-1006"), date("2027-01-12"), date("2027-01-20"), page, 2)
		f.must(err)
		if !l.Opening.Equal(rp(1)) || !l.Closing.Equal(rp(15)) || l.HasMore != (page == 1) {
			t.Errorf("page %d = %+v", page, l)
		}
		for _, e := range l.Entries {
			got = append(got, e.Balance.String())
		}
	}
	if strings.Join(got, ",") != "3,6,10,15" {
		t.Errorf("balances = %v", got)
	}
}

// The ledger of a branch has its own lines and balances, and says when the
// account also holds what belongs to no branch.
func TestAccountLedgerOfBranch(t *testing.T) {
	f := setup(t)
	f.start()
	setClock(t, "2027-01-20")
	var hq string
	f.get(&hq, "SELECT id FROM branches WHERE is_hq")
	bandung := utils.NewID()
	f.exec("INSERT INTO branches (id, code, name, city, is_active) VALUES (?, 'BDG', 'Bandung', 'Bandung', true)", bandung)
	post := func(day, of string, amount int64) {
		var id *string
		if of != "" {
			id = &of
		}
		_, err := f.uc.CreateJournal(ctx, "", entity.JournalInput{ClientID: utils.NewID(), EntryDate: date(day), Description: "uji",
			Lines: []entity.JournalLine{{AccountID: f.id("6-1006"), Debit: rp(amount), BranchID: id}, {AccountID: f.id("1-1509"), Credit: rp(amount), BranchID: id}}})
		f.must(err)
	}
	post("2027-01-11", hq, 1)
	post("2027-01-12", bandung, 10)
	post("2027-01-13", hq, 100)
	post("2027-01-14", bandung, 1000)
	post("2027-01-15", bandung, 10000)
	check := func(of, from, want string) {
		t.Helper()
		in := branch.With(ctx, branch.Scope{All: true, Selected: of})
		var got []string
		for page := 1; page <= 9; page++ {
			l, err := f.uc.AccountLedger(in, f.id("6-1006"), date(from), date("2027-01-20"), page, 1)
			f.must(err)
			if page == 1 {
				got = append(got, l.Opening.String(), l.Closing.String(), fmt.Sprint(l.Shared))
			}
			for _, e := range l.Entries {
				got = append(got, e.Balance.String())
			}
			if !l.HasMore {
				break
			}
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("ledger of %q from %s = %q, want %q", of, from, s, want)
		}
	}
	check("", "2027-01-13", "11 11111 false 111 1111 11111")
	check(hq, "2027-01-13", "1 101 false 101")
	check(bandung, "2027-01-13", "10 11010 false 1010 11010")
	post("2027-01-16", "", 5)
	check("", "2027-01-15", "1111 11116 false 11111 11116")
	check(hq, "2027-01-15", "101 101 true")
	check(bandung, "2027-01-15", "1010 11010 true 11010")
}

func TestAccounts(t *testing.T) {
	f := setup(t)
	f.start()
	save := func(id string, in entity.LedgerAccountInput) (*entity.LedgerAccount, error) {
		return f.uc.SaveAccount(ctx, id, in)
	}
	a, err := save("", entity.LedgerAccountInput{Code: "6-1020", Name: "Pelatihan", Type: entity.LedgerExpense, IsActive: true})
	f.must(err)
	_, err = save("", entity.LedgerAccountInput{Code: "6-1020", Name: "Lain", Type: entity.LedgerExpense, IsActive: true})
	wantCode(t, err, apperror.LedgerCodeTaken)
	_, err = save("", entity.LedgerAccountInput{Code: "1-9", Name: "Kas", Type: entity.LedgerCashBank, IsActive: true})
	wantCode(t, err, apperror.ValidationFailed)
	_, err = save(f.id("sales"), entity.LedgerAccountInput{Code: "4-1001", Name: "Jual", Type: entity.LedgerIncome})
	wantCode(t, err, apperror.LedgerAccountInUse)
	_, err = save(f.id("sales"), entity.LedgerAccountInput{Code: "4-1009", Name: "Jual", Type: entity.LedgerIncome, IsActive: true})
	f.must(err)
	_, err = f.manual("2027-01-05", "6-1020", "1-1509", 9)
	f.must(err)
	_, err = save(a.ID, entity.LedgerAccountInput{Code: "6-1020", Name: "Pelatihan", Type: entity.LedgerEquity, IsActive: true})
	wantCode(t, err, apperror.LedgerAccountInUse)
	wantCode(t, f.uc.DeleteAccount(ctx, a.ID), apperror.LedgerAccountInUse)
	f.must(f.uc.DeleteAccount(ctx, f.id("1-1502")))
}

func TestClosing(t *testing.T) {
	f := setup(t)
	f.start()
	rent := f.record(entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.till, Amount: rp(1000), ExpenseCategoryID: f.category("rent")})
	jan := *date("2027-01-01")
	_, err := f.uc.Close(ctx, jan)
	wantCode(t, err, apperror.ValidationFailed) // not over

	setClock(t, "2027-02-10")
	_, err = f.uc.Close(ctx, jan)
	wantCode(t, err, apperror.LedgerCloseBlocked) // the rent has no journal yet
	f.sync()
	_, err = f.uc.Close(ctx, *date("2027-02-01"))
	wantCode(t, err, apperror.ValidationFailed)
	// The bank's opening was before the books... on the start day, so it wants ticking.
	c, err := f.uc.CheckClose(ctx)
	f.must(err)
	if len(c.Banks) != 1 || c.Ready() {
		t.Fatalf("check = %+v", c)
	}
	r, err := f.fin.CreateReconciliation(ctx, "", entity.BankReconciliationInput{CashAccountID: f.bank, StatementDate: date("2027-01-31"), StatementBalance: rp(1000000)})
	f.must(err)
	_, err = f.fin.Tick(ctx, r.ID, entity.ReconciliationTickInput{All: true, Ticked: true})
	f.must(err)
	_, err = f.fin.Complete(ctx, "", r.ID)
	f.must(err)
	s, err := f.uc.Close(ctx, jan)
	f.must(err)
	if !s.ClosedThrough.Equal(*date("2027-01-31")) {
		t.Errorf("closed through %s", s.ClosedThrough)
	}

	// Nothing dated January goes in any more; a void today does.
	_, err = f.fin.CreateTransaction(ctx, "", entity.CashTransactionInput{ClientID: "z", Type: entity.CashTxOtherIncome,
		CashAccountID: f.till, Amount: rp(5), BusinessDate: date("2027-01-31")})
	wantCode(t, err, apperror.LedgerPeriodClosed)
	_, err = f.manual("2027-01-31", "6-1006", "1-1509", 5)
	wantCode(t, err, apperror.LedgerPeriodClosed)
	_, err = f.fin.VoidTransaction(ctx, "", rent.ID, "salah")
	f.must(err)
	f.exec("UPDATE ledger_queue SET created_at = ?", clock.Now()) // the database has the real clock
	f.sync()
	f.want(map[string]int64{"Sewa": 0})
	var day time.Time
	f.get(&day, "SELECT entry_date FROM ledger_journals WHERE is_void")
	if !day.Equal(*date("2027-02-10")) {
		t.Errorf("void booked on %s", day)
	}

	s, err = f.uc.Reopen(ctx)
	if f.must(err); s.ClosedThrough != nil {
		t.Errorf("still closed through %s", s.ClosedThrough)
	}
}

func TestNewYearRetainsProfit(t *testing.T) {
	f := setup(t)
	f.start()
	f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.till, Amount: rp(7000)})
	f.sync()
	setClock(t, "2028-01-15")
	f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.till, Amount: rp(300)})
	f.sync()
	f.checkBooks()
	bs, err := f.uc.BalanceSheet(ctx, nil)
	f.must(err)
	if !bs.Retained.Equal(rp(7000)) || !bs.CurrentEarnings.Equal(rp(300)) {
		t.Errorf("retained %s, current %s", bs.Retained, bs.CurrentEarnings)
	}
	l, err := f.uc.AccountLedger(ctx, f.id("other_income"), nil, nil, 1, 10)
	f.must(err)
	if !l.Opening.IsZero() || !l.Closing.Equal(rp(300)) {
		t.Errorf("income starts the year at %s", l.Opening)
	}
	if !l.Account.Balance().Equal(rp(300)) {
		t.Errorf("chart shows %s for this year's income", l.Account.Balance())
	}
}

// A document that cannot be booked is kept and retried; the others go on.
func TestFailureDoesNotBlock(t *testing.T) {
	f := setup(t)
	f.start()
	f.exec("INSERT INTO ledger_queue (source, source_id) VALUES ('nonsense', ?)", utils.NewID())
	f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.till, Amount: rp(10)})
	n, _, err := f.uc.Sync(ctx)
	f.must(err)
	s, err := f.uc.State(ctx)
	f.must(err)
	if n != 1 || len(s.Failures) != 1 || s.Failures[0].Source != "nonsense" {
		t.Fatalf("posted %d, failures %+v", n, s.Failures)
	}
}

// A document that never asked for its journal is reported, also when it is one
// of a pair (posted, voided), and the month cannot close. Asking twice books once.
func TestMissingJournals(t *testing.T) {
	f := setup(t)
	clock.Set(nil) // the database has the real clock
	f.exec("UPDATE cash_account_entries SET occurred_at = now() - interval '1 minute'")
	f.start()
	f.sync()
	kept := f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.till, Amount: rp(10)})
	f.post(entity.LedgerCashTransaction, kept.ID)
	o := f.order(50000, 0, 0)
	f.pay(o, 20000)
	missing := func() string {
		t.Helper()
		s, err := f.uc.State(ctx)
		f.must(err)
		var got []string
		for _, m := range s.Missing {
			got = append(got, m.Source)
		}
		return strings.Join(got, ",")
	}
	if got := missing(); got != "" {
		t.Errorf("waiting documents are reported: %s", got)
	}
	f.sync()
	if got := missing(); got != "" {
		t.Errorf("booked documents are reported: %s", got)
	}
	f.post(entity.LedgerCashTransaction, kept.ID)
	f.sync()
	f.want(map[string]int64{"other_income": 10})

	f.exec("UPDATE orders SET status = 'DELIVERED', delivered_at = ? WHERE id = ?", clock.Now(), o.id)
	if got := missing(); got != entity.LedgerOrderDelivered {
		t.Errorf("missing = %q", got)
	}
	c, err := f.uc.CheckClose(ctx)
	if f.must(err); !c.Waiting {
		t.Error("the month closes without a document")
	}
	f.post(entity.LedgerOrderDelivered, o.id)
	f.exec("UPDATE cash_transactions SET status = 'voided', void_reason = 'x', voided_at = ? WHERE id = ?", clock.Now(), kept.ID)
	if got := missing(); got != entity.LedgerCashTransaction {
		t.Errorf("missing = %q", got)
	}
	if err := f.journals.Post(ctx, f.db, "nonsense", kept.ID); err == nil {
		t.Error("an unknown source is accepted")
	}
}

// A count that is undone leaves neither a gain nor a loss.
func TestOpnameReversed(t *testing.T) {
	f := setup(t)
	f.start()
	op := utils.NewID()
	f.move(f.db, "adjustment", "stock_opname", op, nil, -1, -800)
	f.sync()
	f.want(map[string]int64{"inventory_loss": 800, "inventory": -800})
	var lost string
	f.get(&lost, "SELECT id FROM stock_movements WHERE reference_id = ?", op)
	f.must(f.db.Transaction(func(tx *gorm.DB) error {
		f.move(tx, "reversal", "stock_opname", op, nil, 1, 800)
		return tx.Exec("UPDATE stock_movements SET reversal_of_id = ? WHERE reference_id = ? AND id <> ?", lost, op, lost).Error
	}))
	f.sync()
	f.want(map[string]int64{"inventory_loss": 0, "inventory_gain": 0, "inventory": 0})
}

// Starting while documents pour in loses and doubles nothing.
func TestStartWhileBusy(t *testing.T) {
	f := setup(t)
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				if _, err := f.fin.CreateTransaction(ctx, "", entity.CashTransactionInput{ClientID: utils.NewID(),
					Type: entity.CashTxOtherIncome, CashAccountID: f.bank, Amount: rp(100)}); err != nil {
					t.Error(err)
				}
				_, _, _ = f.uc.Sync(ctx)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	today := clock.Today()
	_, err := f.uc.SetStart(ctx, &today)
	f.must(err)
	wg.Wait()
	f.sync()
	f.want(map[string]int64{"BCA": 1010000})
	if b := f.balances(); !b["opening_equity"].Add(b["other_income"]).Equal(rp(1110000)) {
		t.Errorf("opening %s + income %s", b["opening_equity"], b["other_income"])
	}
}

// Starting in the past gives the same books as having started then.
func TestStartInThePast(t *testing.T) {
	scenario := func(f *fixture, start, each func()) {
		step := func(day string, do func()) {
			setClock(t, day)
			do()
			each()
		}
		cost := func(avg int64) {
			f.exec("UPDATE stock_balances SET avg_cost = ? WHERE variant_id = ?", avg, f.variant)
		}
		f.exec("INSERT INTO stock_balances (id, variant_id, warehouse_id, qty_on_hand, avg_cost) VALUES (?, ?, ?, 10, 2500)", utils.NewID(), f.variant, f.store)
		early := f.order(50000, 5000, 10000)
		f.pay(early, 20001)
		setClock(t, "2027-01-10")
		start()
		var late order
		var rent *entity.CashTransaction
		step("2027-01-12", func() { f.deliver(early) })
		step("2027-01-13", func() {
			late = f.order(30000, 0, 0)
			f.pay(late, 12000)
			cost(1300)
			rent = f.record(entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.till, Amount: rp(700), ExpenseCategoryID: f.category("rent")})
			f.account("KECIL", entity.CashTypeCash, 2500)
		})
		step("2027-01-14", func() {
			back := utils.NewID()
			f.exec(`INSERT INTO order_refunds (id, order_id, payment_id, channel_id, amount, via, refund_date)
				VALUES (?, ?, ?, ?, 500, 'gateway', ?)`, back, late.id, late.payment, f.channel, clock.Today())
			f.post(entity.LedgerOrderRefund, back)
			f.refund(early, 300) // a sale given back
			f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.bank, Amount: rp(40)})
			f.record(entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.bank, Amount: rp(6000), ExpenseCategoryID: f.category("courier")})
		})
		step("2027-01-20", func() {
			_, err := f.fin.VoidTransaction(ctx, "", rent.ID, "salah")
			f.must(err)
			f.exec("UPDATE ledger_queue SET created_at = ?", clock.Now())
			// The till ends empty, so only its journals know it.
			f.record(entity.CashTransactionInput{Type: entity.CashTxTransfer, CashAccountID: f.till, ToCashAccountID: &f.bank, Amount: rp(100000)})
		})
	}
	daily := func(f *fixture) string {
		f.checkBooks()
		var out string
		f.get(&out, `SELECT string_agg(a.name || ' ' || d.day || ' ' || d.debit || ' ' || d.credit, E'\n' ORDER BY a.name, d.day)
			FROM ledger_daily d JOIN ledger_accounts a ON a.id = d.account_id`)
		return out
	}
	live := setup(t)
	scenario(live, live.start, live.sync)

	past := setup(t)
	scenario(past, func() {}, func() {})
	_, err := past.uc.SetStart(ctx, date("2027-01-10"))
	past.must(err)
	past.sync()
	if a, b := daily(live), daily(past); a != b {
		t.Errorf("started then:\n%s\n\nstarted later:\n%s", a, b)
	}
	past.want(map[string]int64{"LACI": 0, "BCA": 1094040, "courier_payable": 4000, "KECIL": 2500, "inventory": 13000, "opening_equity": 1147501})
	var first string
	past.get(&first, "SELECT source FROM ledger_journals ORDER BY number LIMIT 1")
	if first != entity.LedgerOpeningBalance {
		t.Errorf("the first journal is %s", first)
	}
	// What comes next follows as usual.
	past.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: past.bank, Amount: rp(10)})
	past.sync()
	past.want(map[string]int64{"other_income": 50})
}

// One payment for the orders of two branches is one amount of money and two
// debts; each branch earns its own order, and the company keeps the rest.
func TestBranches(t *testing.T) {
	f := setup(t)
	f.start()
	bandung := utils.NewID()
	f.exec("INSERT INTO branches (id, code, name, city, is_active) VALUES (?, 'BDG', 'Bandung', 'Bandung', true)", bandung)
	a, b := f.order(100000, 10000, 15000), f.order(40000, 0, 5000)
	f.exec("DELETE FROM payments WHERE id = ?", b.payment)
	f.exec("UPDATE orders SET branch_id = ?, checkout_id = (SELECT checkout_id FROM orders WHERE id = ?) WHERE id = ?", bandung, a.id, b.id)
	f.exec("UPDATE payments SET amount = 150000 WHERE id = ?", a.payment)
	f.exec("INSERT INTO payment_orders (payment_id, order_id, amount) VALUES (?, ?, 45000)", a.payment, b.id)
	b.payment = a.payment
	f.pay(a, 60000)
	f.sync()
	j, err := f.uc.Journals(ctx, entity.JournalFilter{Sources: []string{entity.LedgerOrderPayment}})
	f.must(err)
	one, err := f.uc.Journal(ctx, j.Items[0].ID)
	f.must(err)
	if len(j.Items) != 1 || len(one.Lines) != 4 || one.Lines[0].BranchName != "Pusat" || !one.Lines[0].Debit.Equal(rp(105000)) ||
		one.Lines[1].BranchName != "Bandung" || !one.Lines[1].Debit.Equal(rp(45000)) || one.Lines[2].BranchName != "Pusat" ||
		one.Lines[3].BranchName != "Bandung" || !one.Lines[3].Credit.Equal(rp(45000)) || !strings.Contains(one.SourceNumber, b.id[24:]) {
		t.Fatalf("payment journal = %+v", one)
	}
	f.want(map[string]int64{"clearing": 150000, "customer_deposits": 150000})

	f.exec("UPDATE orders SET status = 'PAID', paid_at = ? WHERE id = ?", clock.Now(), b.id)
	f.deliver(a)
	f.deliver(b)
	rent := func(branch string, amount int64) {
		f.record(entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.bank, BranchID: branch, Amount: rp(amount), ExpenseCategoryID: f.category("rent")})
	}
	rent(bandung, 7000)
	rent("", 3000)
	f.sync()
	check := func() {
		t.Helper()
		f.checkBooks()
		is, err := f.uc.IncomeStatement(ctx, date("2027-01-01"), date("2027-12-31"), "")
		f.must(err)
		var got []string
		for _, b := range is.Branches {
			got = append(got, b.BranchName+" "+b.NetSales.String()+" "+b.NetProfit.String())
		}
		// a: 90.000 + 15.000 - 60.000 - 15.000 courier; b: 40.000 + 5.000 - 5.000 - 7.000 rent.
		if want := "Pusat 105000 30000|Bandung 45000 33000| 0 -3000"; strings.Join(got, "|") != want || !is.NetProfit.Equal(rp(60000)) {
			t.Errorf("branches = %q, want %q, net %s", got, want, is.NetProfit)
		}
	}
	check()
	// The gateway's fee is split by what each branch's orders are worth:
	// 105.000 and 45.000 of 150.000. Cancelling the payout takes both back.
	of := func(account string) string {
		t.Helper()
		var got []string
		f.must(f.db.Raw(`SELECT COALESCE(b.name, '-') || ' ' || trim_scale(sum(l.debit - l.credit)) FROM ledger_lines l
			JOIN ledger_accounts a ON a.id = l.account_id LEFT JOIN branches b ON b.id = l.branch_id
			WHERE a.id = ? AND l.journal_id IN (SELECT id FROM ledger_journals WHERE source IN ('order_payment', 'clearing_settlement'))
			GROUP BY b.name ORDER BY b.name DESC`, account).Scan(&got).Error)
		return strings.Join(got, "|")
	}
	s, err := f.fin.CreateSettlement(ctx, "", entity.ClearingSettlementInput{ClientID: "split", CashAccountID: f.bank, Fee: rp(1001),
		PaymentIDs: []string{a.payment}})
	f.must(err)
	f.sync()
	fee, clearing, bank := f.id("6-2001"), f.id("clearing"), ""
	f.get(&bank, "SELECT account_id FROM ledger_links WHERE ref_id = ?", f.bank)
	got := of(fee) + " / " + of(bank) + " / " + of(clearing)
	if got != "Pusat 701|Bandung 300 / Pusat 104299|Bandung 44700 / Pusat 0|Bandung 0" &&
		got != "Pusat 700|Bandung 301 / Pusat 104300|Bandung 44699 / Pusat 0|Bandung 0" {
		t.Errorf("fee, bank and clearing by branch = %q", got)
	}
	f.checkBooks()
	_, err = f.fin.CancelSettlement(ctx, "", s.ID, "salah")
	f.must(err)
	f.sync()
	if got := of(fee) + " / " + of(bank) + " / " + of(clearing); got != "Pusat 0|Bandung 0 / Pusat 0|Bandung 0 / Pusat 105000|Bandung 45000" {
		t.Errorf("fee, bank and clearing by branch after cancelling = %q", got)
	}
	check()
	setClock(t, "2028-01-15")
	f.exec("UPDATE ledger_state SET closed_through = '2027-12-31'")
	_, err = f.uc.CloseYear(ctx, "", 2027)
	f.must(err)
	check()
	var left int
	f.get(&left, `SELECT count(*) FROM (SELECT account_id, branch_id FROM ledger_daily d JOIN ledger_accounts a ON a.id = d.account_id
		WHERE a.type IN ('income', 'cogs', 'expense') GROUP BY 1, 2 HAVING sum(debit) <> sum(credit)) x`)
	if left != 0 {
		t.Errorf("%d accounts still hold a branch's profit after closing", left)
	}
	_, err = f.uc.ReopenYear(ctx, "", 2027)
	f.must(err)
	check()
}

func TestYearClosing(t *testing.T) {
	f := setup(t)
	f.start()
	f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.till, Amount: rp(7000)})
	f.record(entity.CashTransactionInput{Type: entity.CashTxExpense, CashAccountID: f.till, Amount: rp(2000), ExpenseCategoryID: f.category("rent")})
	f.sync()
	setClock(t, "2028-01-15")
	f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.till, Amount: rp(300)})
	f.sync()

	_, err := f.uc.CloseYear(ctx, "", 2028)
	wantCode(t, err, apperror.ValidationFailed) // 2027 comes first
	_, err = f.uc.CloseYear(ctx, "", 2027)
	wantCode(t, err, apperror.LedgerYearBlocked)
	f.exec("UPDATE ledger_state SET closed_through = '2027-12-31'")
	years, err := f.uc.Years(ctx)
	f.must(err)
	if len(years) != 2 || !years[1].Ready || years[0].Ready || !years[1].Profit.Equal(rp(5000)) {
		t.Fatalf("years = %+v", years)
	}

	check := func(retained, account int64) {
		t.Helper()
		f.checkBooks()
		bs, err := f.uc.BalanceSheet(ctx, nil)
		f.must(err)
		if !bs.Retained.Equal(rp(retained)) || !bs.CurrentEarnings.Equal(rp(300)) {
			t.Errorf("retained %s, current %s", bs.Retained, bs.CurrentEarnings)
		}
		if got := f.balances()["retained_earnings"]; !got.Equal(rp(account)) {
			t.Errorf("retained earnings account = %s, want %d", got, account)
		}
		// The year's statement keeps its profit either way.
		is, err := f.uc.IncomeStatement(ctx, date("2027-01-01"), date("2027-12-31"), "")
		f.must(err)
		if !is.NetProfit.Equal(rp(5000)) {
			t.Errorf("2027 profit = %s", is.NetProfit)
		}
	}
	check(5000, 0)
	years, err = f.uc.CloseYear(ctx, "", 2027)
	f.must(err)
	if y := years[1]; y.ClosedAt == nil || y.JournalID == nil || !y.Profit.Equal(rp(5000)) || years[0].Ready {
		t.Errorf("years = %+v", years)
	}
	check(0, 5000)
	_, err = f.uc.CloseYear(ctx, "", 2027)
	wantCode(t, err, apperror.ValidationFailed)
	_, err = f.uc.Reopen(ctx) // December holds the closing journal
	wantCode(t, err, apperror.LedgerYearClosed)
	_, err = f.uc.ReverseJournal(ctx, "", *years[1].JournalID, "x")
	wantCode(t, err, apperror.LedgerJournalAutomatic)

	_, err = f.uc.ReopenYear(ctx, "", 2028)
	wantCode(t, err, apperror.ValidationFailed)
	_, err = f.uc.ReopenYear(ctx, "", 2027)
	f.must(err)
	check(5000, 0)
	_, err = f.uc.CloseYear(ctx, "", 2027)
	f.must(err)
	check(0, 5000)

	// A year with nothing to move closes too.
	setClock(t, "2030-01-02")
	f.exec("UPDATE ledger_state SET closed_through = '2029-12-31'")
	_, err = f.uc.CloseYear(ctx, "", 2028)
	f.must(err)
	years, err = f.uc.CloseYear(ctx, "", 2029)
	f.must(err)
	if y := years[1]; y.ClosedAt == nil || y.JournalID != nil {
		t.Errorf("2029 = %+v", y)
	}
	f.checkBooks()
}

// A year from April to March: 2027 opens in the year that began in 2026.
func TestFiscalYear(t *testing.T) {
	f := setup(t)
	f.start()
	_, err := f.uc.SetFiscalMonth(ctx, 13)
	wantCode(t, err, apperror.ValidationFailed)
	s, err := f.uc.SetFiscalMonth(ctx, 4)
	if f.must(err); s.FiscalMonth != 4 {
		t.Fatalf("state = %+v", s)
	}
	income := func(day string, amount int64) {
		setClock(t, day)
		f.record(entity.CashTransactionInput{Type: entity.CashTxOtherIncome, CashAccountID: f.till, Amount: rp(amount)})
		f.sync()
	}
	income("2027-03-31", 7000)
	income("2027-04-01", 300)
	setClock(t, "2028-02-10") // still the year that began in April 2027

	check := func(retained, account int64) {
		t.Helper()
		bs, err := f.uc.BalanceSheet(ctx, nil)
		f.must(err)
		if !bs.Retained.Equal(rp(retained)) || !bs.CurrentEarnings.Equal(rp(300)) {
			t.Errorf("retained %s, current %s", bs.Retained, bs.CurrentEarnings)
		}
		f.want(map[string]int64{"other_income": 300, "retained_earnings": account})
	}
	check(7000, 0)
	years, err := f.uc.Years(ctx)
	f.must(err)
	if len(years) != 2 || years[1].Year != 2026 || !years[1].Start.Equal(*date("2026-04-01")) || !years[1].End.Equal(*date("2027-03-31")) ||
		!years[1].Profit.Equal(rp(7000)) || !years[0].Profit.Equal(rp(300)) {
		t.Fatalf("years = %+v", years)
	}

	f.exec("UPDATE ledger_state SET closed_through = '2027-02-28'")
	_, err = f.uc.CloseYear(ctx, "", 2026)
	wantCode(t, err, apperror.LedgerYearBlocked)
	f.exec("UPDATE ledger_state SET closed_through = '2027-03-31'")
	years, err = f.uc.CloseYear(ctx, "", 2026)
	f.must(err)
	check(0, 7000)
	months, err := f.uc.Months(ctx) // the closing leaves March's income as earned
	f.must(err)
	if n := len(months); n != 12 || months[0].Month.Format("2006-01") != "2027-03" || !months[0].Income.Equal(rp(7000)) ||
		!months[0].Cost.IsZero() || !months[1].Income.Equal(rp(300)) || !months[2].Income.IsZero() {
		t.Errorf("months = %+v", months)
	}
	j, err := f.uc.Journal(ctx, *years[1].JournalID)
	f.must(err)
	if !j.EntryDate.Equal(*date("2027-03-31")) || j.SourceNumber != "2026/2027" {
		t.Errorf("closing journal %s %s", j.EntryDate, j.SourceNumber)
	}
	_, err = f.uc.Reopen(ctx)
	wantCode(t, err, apperror.LedgerYearClosed)
	_, err = f.uc.SetFiscalMonth(ctx, 1)
	wantCode(t, err, apperror.LedgerYearClosed)
	_, err = f.uc.ReopenYear(ctx, "", 2026)
	f.must(err)
	_, err = f.uc.SetFiscalMonth(ctx, 1)
	f.must(err)
	// By calendar year both fall in 2027.
	bs, err := f.uc.BalanceSheet(ctx, date("2027-12-31"))
	f.must(err)
	if !bs.CurrentEarnings.Equal(rp(7300)) || !bs.Retained.IsZero() {
		t.Errorf("calendar year: %s, retained %s", bs.CurrentEarnings, bs.Retained)
	}
}
