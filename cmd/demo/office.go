package main

import (
	"fmt"
	"os"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
)

// What the office does: refunds, payouts, suppliers, restocking and costs.

type branch struct {
	ID, Code, Name string
	IsHq           bool
	// warehouse is the one online orders ship from.
	warehouse string
	// counter is the warehouse the store itself sells from: its own, or the online one.
	counter string
	// keeper is the admin who does the branch's work.
	keeper  string
	drivers []string
	// till takes the drivers' cash; petty pays small costs.
	till, petty string
}

type staff struct {
	branches []*branch
	owner    string
	bank     string
}

func (s *staff) keeper(branchID string) string {
	for _, b := range s.branches {
		if b.ID == branchID {
			return b.keeper
		}
	}
	return s.owner
}

func (d *demo) loadStaff() error {
	db := d.db.WithContext(d.ctx)
	if err := db.Raw(`SELECT a.id FROM admins a WHERE a.is_active
  AND NOT EXISTS (SELECT 1 FROM delivery_drivers dr WHERE dr.admin_id = a.id)
  AND EXISTS (SELECT 1 FROM admin_branches ab WHERE ab.admin_id = a.id AND ab.branch_id IS NULL)
ORDER BY a.created_at LIMIT 1`).Scan(&d.owner).Error; err != nil {
		return err
	}
	if err := db.Raw("SELECT id FROM cash_accounts WHERE type = 'bank' AND is_active AND branch_id IS NULL ORDER BY created_at LIMIT 1").
		Scan(&d.bank).Error; err != nil {
		return err
	}
	if d.owner == "" || d.bank == "" {
		return fmt.Errorf("the demo needs an admin for all branches and a shared bank account")
	}
	if err := db.Raw("SELECT id, code, name, is_hq FROM branches WHERE is_active ORDER BY is_hq DESC, code").Scan(&d.branches).Error; err != nil {
		return err
	}
	for _, b := range d.branches {
		b.keeper = d.owner
		var keeper string
		if err := db.Raw(`SELECT a.id FROM admins a JOIN admin_branches ab ON ab.admin_id = a.id AND ab.branch_id = ?
WHERE a.is_active AND NOT EXISTS (SELECT 1 FROM delivery_drivers dr WHERE dr.admin_id = a.id) ORDER BY a.created_at LIMIT 1`, b.ID).
			Scan(&keeper).Error; err != nil {
			return err
		}
		if keeper != "" {
			b.keeper = keeper
		}
		if err := db.Raw("SELECT admin_id FROM delivery_drivers WHERE is_active AND branch_id = ? ORDER BY admin_id", b.ID).
			Scan(&b.drivers).Error; err != nil {
			return err
		}
		if err := db.Raw("SELECT id FROM warehouses WHERE is_active AND is_online AND branch_id = ? LIMIT 1", b.ID).
			Scan(&b.warehouse).Error; err != nil {
			return err
		}
		b.counter = b.warehouse
		if err := db.Raw("SELECT id FROM warehouses WHERE is_active AND NOT is_online AND branch_id = ? ORDER BY created_at LIMIT 1", b.ID).
			Scan(&b.counter).Error; err != nil {
			return err
		}
		// The system account is the till; a second one, if any, is petty cash.
		var cash []string
		if err := db.Raw("SELECT id FROM cash_accounts WHERE type = 'cash' AND is_active AND branch_id = ? ORDER BY is_system DESC, created_at", b.ID).
			Scan(&cash).Error; err != nil {
			return err
		}
		if len(cash) == 0 || b.warehouse == "" {
			return fmt.Errorf("branch %s needs a cash account and an online warehouse", b.Name)
		}
		b.till, b.petty = cash[0], cash[min(1, len(cash)-1)]
	}
	return nil
}

var months = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

func rp(n int64) decimal.Decimal { return decimal.NewFromInt(n) }

// cost is an expense that comes back every month. Amounts are between min and
// max, in whole thousands.
type cost struct {
	day                int
	hq, petty          bool
	category, name     string
	payee              string
	min, max           int64
	monthly, perBranch bool
}

var costs = []cost{
	{day: 3, hq: true, category: "Sewa", name: "Sewa ruko", payee: "Pemilik ruko", min: 1_500_000, max: 1_500_000, monthly: true},
	{day: 3, category: "Sewa", name: "Sewa ruko", payee: "Pemilik ruko Melawai", min: 1_500_000, max: 1_500_000, monthly: true, perBranch: true},
	{day: 4, petty: true, category: "Kemasan", name: "Kardus, lakban, dan bubble wrap", payee: "Toko Kemasan Jaya", min: 150_000, max: 210_000},
	{day: 8, hq: true, petty: true, category: "Kemasan", name: "Kardus, lakban, dan bubble wrap", payee: "Toko Kemasan Jaya", min: 190_000, max: 260_000},
	{day: 8, petty: true, category: "Transportasi", name: "Bensin kurir", min: 90_000, max: 135_000, perBranch: true},
	{day: 10, hq: true, petty: true, category: "Transportasi", name: "Bensin antar pesanan", min: 120_000, max: 175_000},
	{day: 12, hq: true, category: "Iklan & Promosi", name: "Iklan media sosial", min: 400_000, max: 750_000, monthly: true},
	{day: 12, category: "Iklan & Promosi", name: "Iklan media sosial", min: 180_000, max: 260_000, monthly: true, perBranch: true},
	{day: 18, petty: true, category: "Kemasan", name: "Kardus dan lakban", payee: "Toko Kemasan Jaya", min: 80_000, max: 125_000},
	{day: 21, petty: true, category: "Transportasi", name: "Bensin kurir", min: 90_000, max: 135_000, perBranch: true},
	{day: 24, hq: true, petty: true, category: "Transportasi", name: "Bensin antar pesanan", min: 120_000, max: 175_000},
	{day: 25, hq: true, category: "Gaji & Upah", name: "Gaji karyawan", payee: "Karyawan toko", min: 2_500_000, max: 2_500_000, monthly: true},
	{day: 25, category: "Gaji & Upah", name: "Gaji karyawan", payee: "Karyawan toko", min: 2_000_000, max: 2_000_000, monthly: true, perBranch: true},
	{day: 28, hq: true, category: "Listrik, Air & Internet", name: "Listrik dan internet", min: 380_000, max: 430_000, monthly: true},
	{day: 28, category: "Listrik, Air & Internet", name: "Listrik dan internet", min: 270_000, max: 340_000, monthly: true, perBranch: true},
}

func (d *demo) office(day time.Time) error {
	for _, do := range []func(time.Time) error{d.topUp, d.monthlyCosts, d.loan, d.courierBill, d.payout, d.suppliers, d.restock, d.bankCash} {
		if err := do(day); err != nil {
			return err
		}
		d.wait(2*time.Minute, 5*time.Minute)
	}
	return nil
}

func (d *demo) balance(account string) (decimal.Decimal, error) {
	var out decimal.Decimal
	err := d.db.WithContext(d.ctx).Raw("SELECT balance FROM cash_accounts WHERE id = ?", account).Row().Scan(&out)
	return out, err
}

func (d *demo) category(name string) (string, error) {
	var id string
	err := d.db.WithContext(d.ctx).Raw("SELECT id FROM expense_categories WHERE name = ? AND is_active", name).Scan(&id).Error
	return id, err
}

// book posts one cash transaction of today; key makes it happen once.
func (d *demo) book(key, actor string, in entity.CashTransactionInput) error {
	in.ClientID = "demo-" + clock.Today().Format("20060102") + "-" + key
	d.count.payments++
	_, err := d.ctn.FinanceUsecase.CreateTransaction(d.ctx, actor, in)
	return d.soft(in.Description, err)
}

func (d *demo) expense(key, category, actor string, in entity.CashTransactionInput) error {
	id, err := d.category(category)
	if err != nil {
		return err
	}
	if id == "" {
		fmt.Fprintf(os.Stderr, "  no expense category %q: %s skipped\n", category, in.Description)
		d.count.skipped++
		return nil
	}
	in.Type, in.ExpenseCategoryID = entity.CashTxExpense, &id
	return d.book(key, actor, in)
}

// topUp fills petty cash on the 5th, and any cash box too empty for the week.
func (d *demo) topUp(day time.Time) error {
	for _, b := range d.branches {
		have, err := d.balance(b.petty)
		if err != nil {
			return err
		}
		monthly := b.petty != b.till && day.Day() == 5
		if have.GreaterThanOrEqual(rp(300_000)) && (!monthly || have.GreaterThan(rp(2_000_000))) {
			continue
		}
		to := b.petty
		if err := d.book("topup-"+b.Code, d.owner, entity.CashTransactionInput{Type: entity.CashTxTransfer, BranchID: b.ID, CashAccountID: d.bank,
			ToCashAccountID: &to, Amount: rp(1_000_000), Description: "Isi kas kecil " + b.Name}); err != nil {
			return err
		}
	}
	return nil
}

func (d *demo) monthlyCosts(day time.Time) error {
	for i, c := range costs {
		if c.day != day.Day() {
			continue
		}
		for _, b := range d.branches {
			if b.IsHq != c.hq {
				continue
			}
			amount := c.min + d.rng.Int64N((c.max-c.min)/1000+1)*1000
			name := c.name
			if c.perBranch {
				name += " " + b.Name
			}
			if c.monthly {
				name += " " + months[day.Month()-1]
			}
			from := d.bank
			if c.petty {
				from = b.petty
			}
			if err := d.expense(fmt.Sprintf("cost%d-%s", i, b.Code), c.category, b.keeper, entity.CashTransactionInput{BranchID: b.ID,
				CashAccountID: from, Amount: rp(amount), Payee: c.payee, Description: name}); err != nil {
				return err
			}
		}
	}
	return nil
}

// loan pays the 5th's instalment as last month's, and 1% a month on what was
// still owed, until the loan is gone.
func (d *demo) loan(day time.Time) error {
	if day.Day() != 5 {
		return nil
	}
	var last struct {
		AccountID, BranchID string
		Amount, Owed        decimal.Decimal
	}
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT ta.ledger_account_id AS account_id, t.branch_id, t.amount,
       (SELECT COALESCE(sum(credit - debit), 0) FROM ledger_daily WHERE account_id = ta.ledger_account_id) AS owed
FROM cash_transactions t JOIN cash_transaction_accounts ta ON ta.cash_transaction_id = t.id
WHERE t.type = 'account_out' AND t.status = 'posted' AND t.description LIKE 'Pokok pinjaman%'
ORDER BY t.business_date DESC LIMIT 1`).Scan(&last).Error; err != nil {
		return err
	}
	if last.AccountID == "" || !last.Owed.IsPositive() {
		return nil
	}
	month := months[day.Month()-1]
	if err := d.expense("interest", "Bunga Pinjaman", d.owner, entity.CashTransactionInput{BranchID: last.BranchID, CashAccountID: d.bank,
		Amount: last.Owed.Div(rp(100)).Round(0), Payee: "Bank BCA", Description: "Bunga pinjaman " + month}); err != nil {
		return err
	}
	return d.book("principal", d.owner, entity.CashTransactionInput{Type: entity.CashTxAccountOut, BranchID: last.BranchID, CashAccountID: d.bank,
		LedgerAccountID: &last.AccountID, Amount: decimal.Min(last.Amount, last.Owed), Payee: "Bank BCA", Description: "Pokok pinjaman " + month})
}

// courierBill pays on the 28th what the books say the couriers are owed.
func (d *demo) courierBill(day time.Time) error {
	if day.Day() != 28 {
		return nil
	}
	if err := d.journals(); err != nil {
		return err
	}
	for _, b := range d.branches {
		var owed decimal.Decimal
		if err := d.db.WithContext(d.ctx).Raw(`
SELECT COALESCE(sum(y.credit - y.debit), 0) FROM ledger_daily y JOIN ledger_accounts a ON a.id = y.account_id
WHERE a.system_key = 'courier_payable' AND y.branch_id = ?`, b.ID).Row().Scan(&owed); err != nil {
			return err
		}
		if !owed.IsPositive() {
			continue
		}
		if err := d.expense("courier-"+b.Code, "Ongkos Kirim ke Kurir", b.keeper, entity.CashTransactionInput{BranchID: b.ID, CashAccountID: d.bank,
			Amount: owed, Payee: "Kilat & Sigap", Description: "Tagihan ongkir kurir " + b.Name + " " + months[day.Month()-1]}); err != nil {
			return err
		}
	}
	return nil
}

// payout is the gateway paying on Mondays what shoppers paid before today.
func (d *demo) payout(day time.Time) error {
	if day.Weekday() != time.Monday {
		return nil
	}
	items, _, err := d.ctn.FinanceUsecase.PendingItems(d.ctx, d.ctn.PaymentSandbox.Name(), "")
	if err != nil {
		return err
	}
	in := entity.ClearingSettlementInput{ClientID: "demo-payout-" + day.Format("20060102"), CashAccountID: d.bank,
		ReferenceNo: "SBX-" + day.Format("060102")}
	net := decimal.Zero
	for _, it := range items {
		if !it.Date.Before(clock.Today()) {
			continue
		}
		if it.Kind == entity.ClearingRefund {
			in.RefundIDs = append(in.RefundIDs, it.ID)
		} else {
			in.PaymentIDs = append(in.PaymentIDs, it.ID)
		}
		in.Fee, net = in.Fee.Add(it.Fee), net.Add(it.Amount)
	}
	if !net.GreaterThan(in.Fee) {
		return nil // nothing yet, or more refunds than sales: next week
	}
	in.Fee = in.Fee.Round(0)
	d.count.payments++
	_, err = d.ctn.FinanceUsecase.CreateSettlement(d.ctx, d.owner, in)
	return d.soft("payout", err)
}

// refund sends back the money of paid orders the demo itself cancelled. One
// that somebody cancelled in the dashboard is theirs to refund.
func (d *demo) refund() error {
	var rows []struct{ OrderNo, BranchID string }
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT o.order_no, o.branch_id FROM orders o JOIN checkouts c ON c.id = o.checkout_id
WHERE o.needs_refund AND o.status = 'CANCELLED' AND c.idempotency_key LIKE 'demo-%' ORDER BY o.created_at`).Scan(&rows).Error; err != nil {
		return err
	}
	for _, o := range rows {
		_, err := d.ctn.OrderUsecase.RefundDone(d.ctx, o.OrderNo, d.keeper(o.BranchID), entity.OrderRefundInput{Via: entity.RefundGateway})
		if err := d.soft("refund "+o.OrderNo, err); err != nil {
			return err
		}
	}
	return nil
}

// suppliers pays what is due, oldest first, as long as the bank keeps enough
// for the other costs; the rest waits for the next day.
func (d *demo) suppliers(time.Time) error {
	var due []struct {
		ID, Number, SupplierID, BranchID string
		Owed                             decimal.Decimal
	}
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT id, number, supplier_id, branch_id, total_amount - paid_amount AS owed FROM purchases
WHERE status = 'posted' AND paid_amount < total_amount AND due_date <= ? ORDER BY due_date, number`, clock.Today()).Scan(&due).Error; err != nil {
		return err
	}
	have, err := d.balance(d.bank)
	if err != nil {
		return err
	}
	for _, p := range due {
		if have.Sub(p.Owed).LessThan(rp(15_000_000)) {
			break
		}
		_, err := d.ctn.PurchasingUsecase.CreatePayment(d.ctx, d.owner, entity.SupplierPaymentInput{
			ClientID: "demo-" + clock.Today().Format("20060102") + "-" + p.ID, SupplierID: p.SupplierID, BranchID: p.BranchID,
			Method: entity.MethodTransfer, Reference: "TRF " + p.Number, Amount: p.Owed, CashAccountID: d.bank,
			Allocations: []entity.PaymentAllocationInput{{PurchaseID: p.ID, Amount: p.Owed}}})
		if err := d.soft("payment of "+p.Number, err); err != nil {
			return err
		}
		if err == nil {
			have = have.Sub(p.Owed)
			d.count.payments++
		}
	}
	return nil
}

// restock orders, one branch a day, what sold lately and is nearly gone, from
// the supplier it came from last time and at that price.
func (d *demo) restock(day time.Time) error {
	for i, b := range d.branches {
		// Tuesday for the first branch, Wednesday for the second, and so on.
		if int(day.Weekday()) != 2+i%5 {
			continue
		}
		places := []string{b.warehouse}
		if b.counter != b.warehouse {
			places = append(places, b.counter)
		}
		for _, place := range places {
			if err := d.restockAt(day, b, place); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *demo) restockAt(day time.Time, b *branch, place string) error {
	var low []struct {
		VariantID, UomID, SupplierID string
		Terms                        int
		Cost, Sold, Have             decimal.Decimal
	}
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT v.id AS variant_id, v.uom_id, l.supplier_id, s.payment_term_days AS terms, v.last_purchase_cost AS cost, sold.qty AS sold, sb.qty_available AS have
FROM (SELECT variant_id, sum(qty) AS qty
      FROM (SELECT i.variant_id, i.quantity AS qty FROM order_items i JOIN orders o ON o.id = i.order_id
            WHERE @online AND o.branch_id = @branch AND o.created_at > @since AND o.status NOT IN ('CANCELLED', 'EXPIRED', 'PENDING_PAYMENT')
            UNION ALL
            SELECT l.variant_id, l.qty * l.factor FROM store_sale_lines l JOIN store_sales s ON s.id = l.store_sale_id
            WHERE s.warehouse_id = @warehouse AND s.sold_at > @since AND s.status = 'posted') x GROUP BY 1) sold
JOIN product_variants v ON v.id = sold.variant_id AND v.is_active AND v.last_purchase_cost > 0
JOIN products p ON p.id = v.product_id AND p.status = 'active' AND NOT p.is_lot_tracked
JOIN stock_balances sb ON sb.variant_id = v.id AND sb.warehouse_id = @warehouse AND sb.batch_id IS NULL
JOIN LATERAL (SELECT pu.supplier_id FROM purchase_lines pl JOIN purchases pu ON pu.id = pl.purchase_id
      WHERE pl.variant_id = v.id AND pu.status = 'posted' AND pu.supplier_id IS NOT NULL ORDER BY pu.business_date DESC, pu.id DESC LIMIT 1) l ON true
JOIN suppliers s ON s.id = l.supplier_id AND s.is_active
WHERE sb.qty_available <= greatest(2, sold.qty * 0.4)
ORDER BY l.supplier_id, v.id`, map[string]any{"branch": b.ID, "warehouse": place, "online": place == b.warehouse, "since": d.at.AddDate(0, 0, -30)}).Scan(&low).Error; err != nil {
		return err
	}
	for from := 0; from < len(low); {
		to := from
		sup := low[from].SupplierID
		in := entity.PurchaseInput{SupplierID: &sup, WarehouseID: place, PaymentType: entity.PayCredit,
			SupplierInvoiceNo: fmt.Sprintf("INV/%s/%04d", day.Format("0601"), d.rng.IntN(10000)), Notes: "Isi ulang stok"}
		if low[from].Terms == 0 {
			in.PaymentType, in.CashAccountID = entity.PayCash, &d.bank
		}
		for ; to < len(low) && low[to].SupplierID == sup && len(in.Lines) < 40; to++ {
			x := low[to]
			qty := x.Sold.Mul(decimal.NewFromFloat(1.3)).Sub(x.Have).Ceil()
			in.Lines = append(in.Lines, entity.PurchaseLineInput{VariantID: x.VariantID, UnitID: x.UomID,
				Qty: decimal.Max(qty, rp(4)), UnitPrice: x.Cost.Round(0)})
		}
		from = to
		p, err := d.ctn.PurchasingUsecase.SavePurchase(d.ctx, b.keeper, "", in)
		if err == nil {
			_, err = d.ctn.PurchasingUsecase.PostPurchase(d.ctx, b.keeper, p.ID)
		}
		if err := d.soft("purchase for "+b.Name, err); err != nil {
			return err
		}
		if err == nil {
			d.count.purchases++
		}
		d.wait(3*time.Minute, 8*time.Minute)
	}
	return nil
}

// bankCash brings the tills' notes to the bank on Fridays.
func (d *demo) bankCash(day time.Time) error {
	if day.Weekday() != time.Friday {
		return nil
	}
	for _, b := range d.branches {
		have, err := d.balance(b.till)
		if err != nil {
			return err
		}
		amount := have.Sub(rp(800_000)).Div(rp(100_000)).Floor().Mul(rp(100_000))
		if amount.LessThan(rp(700_000)) {
			continue
		}
		to := d.bank
		if err := d.book("bank-"+b.Code, b.keeper, entity.CashTransactionInput{Type: entity.CashTxTransfer, BranchID: b.ID, CashAccountID: b.till,
			ToCashAccountID: &to, Amount: amount, Description: "Setor tunai " + b.Name + " ke bank"}); err != nil {
			return err
		}
	}
	return nil
}

// monthEnd books the bank's fee and the month's depreciation, as last month's.
// Reconciling and closing stay with the person giving the demo.
func (d *demo) monthEnd(day time.Time) error {
	if day.AddDate(0, 0, 1).Day() != 1 {
		return nil
	}
	hq := d.branches[0]
	month := months[day.Month()-1]
	if err := d.expense("bankfee", "Biaya Bank & Admin", d.owner, entity.CashTransactionInput{BranchID: hq.ID, CashAccountID: d.bank,
		Amount: rp(15_000), Payee: "BCA", Description: "Biaya admin rekening " + month}); err != nil {
		return err
	}
	var lines []entity.JournalLine
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT l.account_id, l.debit, l.credit, l.memo, l.branch_id FROM ledger_lines l
WHERE l.journal_id = (SELECT j.id FROM ledger_journals j WHERE j.source = 'manual' AND j.description LIKE 'Penyusutan %'
    AND j.reverses_id IS NULL AND NOT EXISTS (SELECT 1 FROM ledger_journals r WHERE r.reverses_id = j.id)
    AND j.entry_date < ? ORDER BY j.entry_date DESC, j.number DESC LIMIT 1)
ORDER BY l.id`, clock.Today()).Scan(&lines).Error; err != nil {
		return err
	}
	if len(lines) == 0 {
		return nil
	}
	today := clock.Today()
	_, err := d.ctn.LedgerUsecase.CreateJournal(d.ctx, d.owner, entity.JournalInput{ClientID: "demo-depreciation-" + day.Format("200601"),
		EntryDate: &today, Description: "Penyusutan " + month, Lines: lines})
	return d.soft("depreciation", err)
}
