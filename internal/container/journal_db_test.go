package container_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

// journals writes what waits and fails when a document has no journal.
func (s *shop) journals() {
	s.t.Helper()
	for more := true; more; {
		var err error
		if _, more, err = s.c.LedgerUsecase.Sync(ctx); err != nil {
			s.t.Fatal(err)
		}
	}
	st, err := s.c.LedgerUsecase.State(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	if len(st.Failures) > 0 || len(st.Missing) > 0 {
		s.t.Errorf("not booked: %+v, never asked for: %+v", st.Failures, st.Missing)
	}
}

// Every document that moves money, stock or debt asks for its journal
// (usecase.JournalPosting), once, when it is posted and when it is voided. A new
// source fails here until a document of it is made below.
func TestEveryDocumentHasItsJournal(t *testing.T) {
	m := openMarket(t)
	s := m.shop
	rp := decimal.NewFromInt
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.c.LedgerUsecase.SetStart(ctx, new(clock.Today()))
	must(err)
	s.journals()

	// Two accounts: cash_opening.
	account := func(code string, kind entity.CashAccountType) string {
		a, err := s.c.CashUsecase.SaveAccount(ctx, s.admin, "", entity.CashAccountInput{Code: code, Name: code, Type: kind, Opening: rp(900000)})
		must(err)
		return a.ID
	}
	bank, till := account("BCA", entity.CashTypeBank), account("LACI", entity.CashTypeCash)

	// Money in and out, one voided.
	for i := range 2 {
		c, err := s.c.FinanceUsecase.CreateTransaction(ctx, s.admin, entity.CashTransactionInput{ClientID: utils.NewID(),
			Type: entity.CashTxOtherIncome, CashAccountID: bank, Amount: rp(1000)})
		must(err)
		if i == 1 {
			_, err = s.c.FinanceUsecase.VoidTransaction(ctx, s.admin, c.ID, "salah")
			must(err)
		}
	}

	// Purchases: on credit, paid, the payment voided, some goods sent back; and
	// one in cash, voided with its payment.
	supplier, err := s.c.PurchasingUsecase.SaveSupplier(ctx, "", entity.Supplier{Code: "S1", Name: "Pemasok", IsActive: true})
	must(err)
	buy := func(pay entity.PaymentType, from *string) *entity.Purchase {
		p, err := s.c.PurchasingUsecase.SavePurchase(ctx, s.admin, "", entity.PurchaseInput{SupplierID: &supplier.ID, WarehouseID: s.storage,
			TaxMode: entity.TaxNone, DiscountKind: entity.DiscountAmount, PaymentType: pay, CashAccountID: from,
			Lines: []entity.PurchaseLineInput{{VariantID: s.variants[0], UnitID: s.unit, Qty: rp(4), UnitPrice: rp(7000), DiscountKind: entity.DiscountAmount}}})
		must(err)
		p, err = s.c.PurchasingUsecase.PostPurchase(ctx, s.admin, p.ID)
		must(err)
		return p
	}
	credit := buy(entity.PayCredit, nil)
	paid, err := s.c.PurchasingUsecase.CreatePayment(ctx, s.admin, entity.SupplierPaymentInput{ClientID: utils.NewID(), SupplierID: supplier.ID,
		Method: entity.MethodTransfer, Amount: rp(5000), CashAccountID: bank})
	must(err)
	_, err = s.c.PurchasingUsecase.VoidPayment(ctx, s.admin, paid.ID, "salah")
	must(err)
	back, err := s.c.PurchasingUsecase.SaveReturn(ctx, s.admin, "", entity.PurchaseReturnInput{SupplierID: supplier.ID, WarehouseID: s.storage,
		PurchaseID: &credit.ID, Settlement: entity.SettleReduceDebt,
		Lines: []entity.PurchaseReturnLineInput{{VariantID: s.variants[0], UnitID: s.unit, Qty: rp(1)}}})
	must(err)
	_, err = s.c.PurchasingUsecase.PostReturn(ctx, s.admin, back.ID)
	must(err)
	cash := buy(entity.PayCash, &till)
	_, err = s.c.PurchasingUsecase.VoidPurchase(ctx, s.admin, cash.ID, "salah")
	must(err)

	// Stock: an adjustment, a count, and transfers within a branch and to another.
	must(s.adjust(s.online, 1, entity.ReasonFound))
	count, err := s.c.StockDocUsecase.CreateOpname(ctx, s.admin, entity.OpnameInput{WarehouseID: s.online, Scope: entity.ScopeItems})
	must(err)
	_, err = s.c.StockDocUsecase.CountOpname(ctx, s.admin, count.ID, []entity.StockLineInput{{VariantID: s.variants[1], UnitID: s.unit, Qty: rp(4000)}}, nil)
	must(err)
	_, err = s.c.StockDocUsecase.PostOpname(ctx, s.admin, count.ID)
	must(err)
	must(s.transfer(s.storage, s.online))
	branch, far := utils.NewID(), utils.NewID()
	s.exec("INSERT INTO branches (id, code, name, city, is_active) VALUES (?, 'JKT', 'Jakarta', 'Jakarta', true)", branch)
	s.exec("INSERT INTO warehouses (id, code, name, branch_id) VALUES (?, 'JKT', 'Gudang Jakarta', ?)", far, branch)
	must(s.transfer(s.online, far))

	// Store sales: one with something brought back unfit to sell, one voided.
	sold, err := s.sell(s.sale(till, 10000, 2, s.variants[0], s.variants[2]))
	must(err)
	_, err = s.c.StoreSaleUsecase.Return(ctx, s.admin, sold.ID, entity.StoreSaleReturnInput{ClientID: utils.NewID(), CashAccountID: till, Reason: "Pecah",
		Lines: []entity.StoreSaleReturnLineInput{{SaleLineID: sold.Lines[0].ID, Qty: rp(1)}, {SaleLineID: sold.Lines[1].ID, Qty: rp(1), Restock: true}}})
	must(err)
	wrong, err := s.sell(s.sale(till, 10000, 1, s.variants[0]))
	must(err)
	_, err = s.c.StoreSaleUsecase.Void(ctx, s.admin, wrong.ID, "salah")
	must(err)
	// One on credit, paid later, and the payment voided.
	sri, err := s.c.CustomerUsecase.Save(ctx, "", entity.CustomerInput{Name: "Bu Sri", CreditAllowed: true})
	must(err)
	owed, err := s.sell(s.onCredit(sri.ID, till, 1, 0))
	must(err)
	later, err := s.c.ReceivableUsecase.Pay(ctx, s.admin, entity.ReceivablePaymentInput{ClientID: utils.NewID(), CustomerID: sri.ID, BranchID: owed.BranchID,
		Method: entity.StorePayCash, CashAccountID: till, Amount: rp(4000)})
	must(err)
	_, err = s.c.ReceivableUsecase.VoidPayment(ctx, s.admin, later.ID, "salah")
	must(err)

	// Orders: one completed and paid out, the payout cancelled; one cancelled
	// after payment with its goods lost, and refunded; one never paid.
	order := func(pay bool) (*entity.Order, usecase.OrderAccess) {
		p, err := s.order()
		must(err)
		if pay {
			must(s.pay(p.Order))
		}
		return p.Order, usecase.OrderAccess{Token: p.AccessToken}
	}
	uc := s.c.OrderUsecase
	done, access := order(true)
	_, err = uc.Process(ctx, done.OrderNo, s.admin)
	must(err)
	_, err = uc.Deliver(ctx, done.OrderNo, s.admin)
	must(err)
	_, err = uc.Complete(ctx, done.OrderNo, access)
	must(err)
	var payment string
	s.get(&payment, "SELECT payment_id FROM payment_orders WHERE order_id = ?", done.ID)
	payout, err := s.c.FinanceUsecase.CreateSettlement(ctx, s.admin, entity.ClearingSettlementInput{ClientID: utils.NewID(), CashAccountID: bank,
		Fee: rp(500), PaymentIDs: []string{payment}})
	must(err)
	_, err = s.c.FinanceUsecase.CancelSettlement(ctx, s.admin, payout.ID, "salah")
	must(err)
	lost, _ := order(true)
	_, err = uc.AdminCancel(ctx, lost.OrderNo, s.admin, usecase.AdminCancelInput{Reason: "Rusak"})
	must(err)
	_, err = uc.RefundDone(ctx, lost.OrderNo, s.admin, entity.OrderRefundInput{Via: entity.RefundGateway})
	must(err)
	unpaid, _ := order(false)
	_, err = uc.AdminCancel(ctx, unpaid.OrderNo, s.admin, usecase.AdminCancelInput{Reason: "Batal"})
	must(err)

	// Shopee: one paid out, one sent back and its goods returned.
	m.act(m.buy("SKU-0", 1, 0), "pack", "ship", "deliver", "complete")
	gone := m.buy("SKU-2", 1, 0)
	m.act(gone, "pack", "ship", "fail")
	o := m.order(gone)
	_, err = s.c.MarketplaceUsecase.ReturnGoods(ctx, s.admin, o.ID, entity.MarketplaceReturnInput{ClientID: utils.NewID(),
		Lines: []entity.MarketplaceReturnLine{{LineID: o.Lines[0].ID, Qty: 1, Restock: true}}})
	must(err)

	var got []string
	must(s.db.Raw(`SELECT source || CASE WHEN is_void THEN ' void' ELSE '' END || ' ' || count(DISTINCT source_id)
		FROM ledger_queue GROUP BY source, is_void ORDER BY source, is_void`).Scan(&got).Error)
	want := []string{"cash_opening 2", "cash_transaction 2", "cash_transaction void 1", "clearing_settlement 1", "clearing_settlement void 1",
		"marketplace_order 2", "marketplace_return 1", "marketplace_settlement 2",
		"order_cancelled 1", "order_delivered 1", "order_payment 2", "order_refund 1", "order_stock 2", "purchase 2", "purchase void 1",
		"purchase_return 1", "receivable_payment 1", "receivable_payment void 1", "stock_adjustment 1", "stock_opname 1", "stock_transfer 1", "store_sale 3", "store_sale void 1", "store_sale_return 1", "supplier_payment 2", "supplier_payment void 2"}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("queued:\n%s\n\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, source := range entity.LedgerSources {
		switch source {
		case entity.LedgerManual, entity.LedgerOpeningBalance, entity.LedgerYearClosing:
			continue // written by the ledger itself
		}
		if !slices.ContainsFunc(want, func(w string) bool { return strings.HasPrefix(w, source+" ") }) {
			t.Errorf("no document of %s is made here", source)
		}
	}

	s.journals()
	var stock, booked decimal.Decimal
	s.get(&stock, "SELECT sum(total_cost) FROM stock_movements")
	s.get(&booked, `SELECT sum(l.debit - l.credit) FROM ledger_lines l JOIN ledger_accounts a ON a.id = l.account_id WHERE a.system_key = 'inventory'`)
	if !stock.Equal(booked) {
		t.Errorf("stock is worth %s, the ledger says %s", stock, booked)
	}
	// Three of five pieces stay sold (30,000 for 21,000) and one of the others is lost.
	var net decimal.Decimal
	s.get(&net, `SELECT sum(l.credit - l.debit) FROM ledger_lines l JOIN ledger_journals j ON j.id = l.journal_id
		JOIN ledger_accounts a ON a.id = l.account_id
		WHERE j.source IN ('store_sale', 'store_sale_return') AND a.type IN ('income', 'cogs', 'expense', 'other_income', 'other_expense')`)
	if !net.Equal(rp(2000)) {
		t.Errorf("store sales made %s in the books, want 2000", net)
	}
}
