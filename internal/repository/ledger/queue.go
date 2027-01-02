package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
)

func (r *Repository) Due(ctx context.Context, tx *gorm.DB, now time.Time, limit int) ([]entity.LedgerEvent, bool, error) {
	var rows []struct {
		ID         int64
		Source     string
		SourceID   string
		IsVoid     bool
		MovementID *string
		TxID       int64
		CreatedAt  time.Time
	}
	// Whole transactions only: one's movements share a journal.
	if err := tx.WithContext(ctx).Raw(`
WITH due AS (SELECT id, tx_id FROM ledger_queue WHERE retry_at <= @now ORDER BY id LIMIT @limit)
SELECT id, source, source_id, is_void, movement_id, tx_id, created_at FROM ledger_queue
WHERE retry_at <= @now AND tx_id IN (SELECT tx_id FROM due) ORDER BY id`,
		map[string]any{"now": now, "limit": limit}).Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	var out []entity.LedgerEvent
	index := map[string]int{}
	for _, q := range rows {
		key := fmt.Sprintf("%d/%s/%s/%t", q.TxID, q.Source, q.SourceID, q.IsVoid)
		i, ok := index[key]
		if !ok {
			i = len(out)
			index[key] = i
			out = append(out, entity.LedgerEvent{Source: q.Source, SourceID: q.SourceID, IsVoid: q.IsVoid,
				Date: clock.BusinessDate(q.CreatedAt)})
		}
		out[i].QueueIDs = append(out[i].QueueIDs, q.ID)
		if q.MovementID != nil {
			out[i].Movements = append(out[i].Movements, *q.MovementID)
		}
	}
	return out, len(rows) >= limit, nil
}

// Enqueue puts a document in line in its own transaction: tx_id and created_at
// are that transaction's.
func (r *Repository) Enqueue(ctx context.Context, tx *gorm.DB, source, id string, void bool, movementID *string) error {
	if _, ok := facts[source]; !ok {
		return fmt.Errorf("unknown ledger source %q", source)
	}
	return tx.WithContext(ctx).Exec("INSERT INTO ledger_queue (source, source_id, is_void, movement_id) VALUES (?, ?, ?, ?)",
		source, id, void, movementID).Error
}

// Booked reports whether a document has this journal already. Stock has one per
// transaction, so its events are never the same.
func (r *Repository) Booked(ctx context.Context, tx *gorm.DB, ev *entity.LedgerEvent) (bool, error) {
	if len(ev.Movements) > 0 {
		return false, nil
	}
	var yes bool
	err := tx.WithContext(ctx).Raw("SELECT EXISTS (SELECT 1 FROM ledger_journals WHERE source = ? AND source_id = ? AND is_void = ?)",
		ev.Source, ev.SourceID, ev.IsVoid).Scan(&yes).Error
	return yes, err
}

func (r *Repository) Waiting(ctx context.Context, tx *gorm.DB) (bool, error) {
	var yes bool
	err := r.conn(ctx, tx).Raw("SELECT EXISTS (SELECT 1 FROM ledger_queue)").Scan(&yes).Error
	return yes, err
}

func (r *Repository) Done(ctx context.Context, tx *gorm.DB, ids []int64) error {
	return tx.WithContext(ctx).Exec("DELETE FROM ledger_queue WHERE id IN ?", ids).Error
}

// Fail tries again after a minute, then two, up to an hour.
func (r *Repository) Fail(ctx context.Context, tx *gorm.DB, ids []int64, reason string, now time.Time) error {
	return tx.WithContext(ctx).Exec(`
UPDATE ledger_queue SET attempts = attempts + 1, error = ?,
       retry_at = CAST(? AS timestamptz) + least(attempts + 1, 60) * interval '1 minute' WHERE id IN ?`, reason, now, ids).Error
}

func (r *Repository) ClearQueue(ctx context.Context, tx *gorm.DB) error {
	return tx.WithContext(ctx).Exec("DELETE FROM ledger_queue").Error
}

// documents are all that should have a journal: what the callers of
// JournalPosting send, read back from the books. value is 0 or null when there
// is nothing to book. Movements of one transaction share occurred_at, and so a
// journal.
const documents = `
SELECT source, id, is_void, movement_id, day, value, COALESCE(at, CAST(day AS timestamp) AT TIME ZONE 'Asia/Jakarta') AS at FROM (
    SELECT 'order_payment' AS source, id, false AS is_void, CAST(NULL AS uuid) AS movement_id, COALESCE(paid_at, created_at) AS at, paid_date AS day,
           amount AS value
    FROM payments WHERE status = 'paid'
    UNION ALL
    SELECT 'order_delivered', id, false, NULL, delivered_at, CAST(delivered_at AT TIME ZONE 'Asia/Jakarta' AS date), 1
    FROM orders WHERE status IN ('DELIVERED', 'COMPLETED')
    UNION ALL
    SELECT 'order_cancelled', id, false, NULL, cancelled_at, CAST(cancelled_at AT TIME ZONE 'Asia/Jakarta' AS date), (SELECT sum(total_cost) FROM stock_movements m
           WHERE m.reference_type = 'order' AND m.reference_id = orders.id)
    FROM orders WHERE status = 'CANCELLED' AND (paid_at IS NOT NULL OR EXISTS (SELECT 1 FROM order_cods c WHERE c.order_id = orders.id))
    UNION ALL
    SELECT 'order_refund', id, false, NULL, created_at, refund_date, amount FROM order_refunds
    UNION ALL
    SELECT 'purchase', id, false, NULL, posted_at, business_date, total_amount FROM purchases WHERE status IN ('posted', 'voided')
    UNION ALL
    SELECT 'purchase', id, true, NULL, voided_at, CAST(voided_at AT TIME ZONE 'Asia/Jakarta' AS date), total_amount FROM purchases WHERE status = 'voided'
    UNION ALL
    SELECT 'purchase_return', id, false, NULL, posted_at, business_date, total_amount + cogs_amount FROM purchase_returns WHERE status = 'posted'
    UNION ALL
    SELECT 'supplier_payment', id, false, NULL, created_at, business_date, amount FROM supplier_payments
    WHERE cash_account_id IS NOT NULL AND status IN ('posted', 'voided')
    UNION ALL
    SELECT 'supplier_payment', id, true, NULL, voided_at, CAST(voided_at AT TIME ZONE 'Asia/Jakarta' AS date), amount FROM supplier_payments
    WHERE cash_account_id IS NOT NULL AND status = 'voided'
    UNION ALL
    SELECT 'cash_transaction', id, false, NULL, created_at, business_date, amount FROM cash_transactions WHERE status IN ('posted', 'voided')
    UNION ALL
    SELECT 'cash_transaction', id, true, NULL, voided_at, CAST(voided_at AT TIME ZONE 'Asia/Jakarta' AS date), amount FROM cash_transactions
    WHERE status = 'voided'
    UNION ALL
    SELECT 'clearing_settlement', id, false, NULL, created_at, received_date, gross_amount FROM clearing_settlements
    UNION ALL
    SELECT 'clearing_settlement', id, true, NULL, cancelled_at, CAST(cancelled_at AT TIME ZONE 'Asia/Jakarta' AS date), gross_amount FROM clearing_settlements
    WHERE status = 'cancelled'
    UNION ALL
    SELECT 'cash_opening', id, false, NULL, occurred_at, business_date, amount FROM cash_account_entries WHERE entry_type = 'opening'
    UNION ALL
    SELECT CASE reference_type WHEN 'order' THEN 'order_stock' ELSE reference_type END, reference_id, false, id, occurred_at, business_date, total_cost
    FROM stock_movements WHERE reference_type IN ('order', 'stock_adjustment', 'stock_opname') AND total_cost <> 0
    UNION ALL
    SELECT 'stock_transfer', id, false, NULL, posted_at, business_date, 1 FROM stock_transfers
    WHERE status = 'posted' AND source_branch_id <> dest_branch_id
    UNION ALL
    SELECT 'store_sale', id, false, NULL, posted_at, business_date, goods_amount + cogs_amount FROM store_sales WHERE status IN ('posted', 'voided')
    UNION ALL
    SELECT 'store_sale', id, true, NULL, voided_at, CAST(voided_at AT TIME ZONE 'Asia/Jakarta' AS date), goods_amount + cogs_amount FROM store_sales
    WHERE status = 'voided'
    UNION ALL
    SELECT 'store_sale_return', id, false, NULL, created_at, business_date, total_amount + cogs_amount FROM store_sale_returns
    UNION ALL
    SELECT 'receivable_payment', id, false, NULL, created_at, business_date, amount FROM receivable_payments
    UNION ALL
    SELECT 'receivable_payment', id, true, NULL, voided_at, CAST(voided_at AT TIME ZONE 'Asia/Jakarta' AS date), amount FROM receivable_payments
    WHERE status = 'voided'
    UNION ALL
    SELECT 'marketplace_order', id, false, NULL, booked_at, CAST(booked_at AT TIME ZONE 'Asia/Jakarta' AS date), goods_amount + cogs_amount
    FROM marketplace_orders WHERE booked_at IS NOT NULL
    UNION ALL
    SELECT 'marketplace_settlement', id, false, NULL, settled_at, CAST(settled_at AT TIME ZONE 'Asia/Jakarta' AS date), total_amount
    FROM marketplace_orders WHERE settled_at IS NOT NULL
    UNION ALL
    SELECT 'marketplace_return', id, false, NULL, created_at, business_date, cogs_amount FROM marketplace_returns
) raw`

// Requeue is for documents already there when bookkeeping starts.
func (r *Repository) Requeue(ctx context.Context, tx *gorm.DB, d time.Time) error {
	return tx.WithContext(ctx).Exec(`
INSERT INTO ledger_queue (source, source_id, is_void, movement_id, tx_id, created_at)
SELECT source, id, is_void, movement_id, -dense_rank() OVER (ORDER BY at, source, id, is_void), at
FROM (`+documents+`) e WHERE day >= CAST(? AS date)
ORDER BY at, is_void`, day(&d)).Error
}

// Missing are documents with no journal that do not wait for one either: posted
// without JournalPosting, or by SQL. Books started on a past day hold journals
// from that day on; otherwise earlier ones are in the opening balance.
func (r *Repository) Missing(ctx context.Context, limit int) ([]entity.LedgerFailure, error) {
	out := []entity.LedgerFailure{}
	return out, r.db.WithContext(ctx).Raw(`
WITH booked AS (
    SELECT source, id, is_void, at FROM (`+documents+`) d JOIN ledger_state s
        ON d.at > s.started_at OR (d.day >= s.start_date AND s.start_date < CAST(s.started_at AT TIME ZONE 'Asia/Jakarta' AS date))
    GROUP BY source, id, is_void, at HAVING sum(value) <> 0
), wanted AS (SELECT source, id, is_void, max(at) AS since, count(*) AS n FROM booked GROUP BY source, id, is_void),
   written AS (SELECT source, source_id, is_void, count(*) AS n FROM ledger_journals WHERE source_id IS NOT NULL GROUP BY 1, 2, 3)
SELECT w.source, w.id AS source_id, w.since FROM wanted w
LEFT JOIN written j ON j.source = w.source AND j.source_id = w.id AND j.is_void = w.is_void
WHERE w.n > COALESCE(j.n, 0)
  AND NOT EXISTS (SELECT 1 FROM ledger_queue q WHERE q.source = w.source AND q.source_id = w.id AND q.is_void = w.is_void)
ORDER BY w.since, w.id LIMIT ?`, limit).Scan(&out).Error
}

// courierCost is what order o's courier charges: the price it was booked at, or
// else the rate the shopper was quoted, before any free shipping: the store pays
// that part. The store's own drivers send no bill.
const courierCost = `CASE WHEN o.courier_code IN ('store', 'pickup') THEN 0 ELSE COALESCE((SELECT b.price FROM shipment_bookings b
        WHERE b.order_id = o.id AND b.price > 0 AND b.status NOT IN ('cancelled', 'failed')),
        o.shipping_cost + (SELECT COALESCE(sum(d.shipping_discount), 0) FROM order_promotions d WHERE d.order_id = o.id)) END`

// returned is the part of refund f that gives back what order o was sold for:
// after delivery only what was paid beyond the order's total is still a deposit.
const returned = `CASE WHEN o.delivered_at <= f.created_at THEN GREATEST(0, LEAST(f.amount, o.total
        + (SELECT sum(e.amount) FROM order_refunds e WHERE e.order_id = o.id AND (e.created_at, e.id) <= (f.created_at, f.id))
        - (SELECT COALESCE(sum(po.amount), 0) FROM payment_orders po JOIN payments p ON p.id = po.payment_id
           WHERE po.order_id = o.id AND p.status = 'paid'))) ELSE 0 END`

// movedIn is the branch of the warehouse a document's movements share.
const movedIn = `(SELECT w.branch_id FROM warehouses w WHERE w.id = CAST(min(CAST(warehouse_id AS text)) AS uuid))`

// facts are the queries behind each source; @id is the document, @moves its
// stock movements.
var facts = map[string]string{
	entity.LedgerOrderPayment: `
SELECT (SELECT string_agg(o.order_no, ', ' ORDER BY o.id) FROM payment_orders po JOIN orders o ON o.id = po.order_id
        WHERE po.payment_id = p.id) AS number, p.paid_date AS date, p.amount, COALESCE(c.label, p.provider) AS note,
       (SELECT cash_account_id FROM cash_account_entries
        WHERE reference_type = 'order_payment' AND reference_id = p.id LIMIT 1) AS cash_account_id
FROM payments p LEFT JOIN payment_channels c ON c.id = p.channel_id WHERE p.id = @id`,
	entity.LedgerOrderRefund: `
SELECT o.order_no AS number, o.branch_id, f.refund_date AS date, f.amount, f.note, f.via AS kind, f.cash_account_id, f.created_by AS user_id,
       ` + returned + ` AS returned
FROM order_refunds f JOIN orders o ON o.id = f.order_id WHERE f.id = @id`,
	entity.LedgerOrderDelivered: `
SELECT o.order_no AS number, o.branch_id, CAST(o.delivered_at AT TIME ZONE 'Asia/Jakarta' AS date) AS date, o.contact_name AS note,
       o.total AS amount, o.subtotal AS goods, o.discount, o.shipping_cost AS shipping,
       ` + courierCost + ` AS courier_cost,
       (SELECT id FROM expense_categories WHERE system_key = 'courier') AS category_id,
       (SELECT COALESCE(sum(total_cost), 0) FROM stock_movements WHERE reference_type = 'order' AND reference_id = o.id) AS cost
FROM orders o WHERE o.id = @id`,
	// What did not come back to the shelf when the order was cancelled.
	entity.LedgerOrderCancelled: `
SELECT o.order_no AS number, o.branch_id, CAST(o.cancelled_at AT TIME ZONE 'Asia/Jakarta' AS date) AS date,
       COALESCE(o.cancel_reason, '') AS note,
       (SELECT COALESCE(sum(total_cost), 0) FROM stock_movements WHERE reference_type = 'order' AND reference_id = o.id) AS cost
FROM orders o WHERE o.id = @id`,
	entity.LedgerOrderStock: `
SELECT min(reference_number) AS number, ` + movedIn + ` AS branch_id, min(business_date) AS date, sum(total_cost) AS cost
FROM stock_movements WHERE reference_id = @id AND id IN @moves HAVING count(*) > 0`,
	entity.LedgerStockAdjustment: `
SELECT min(m.reference_number) AS number, ` + movedIn + ` AS branch_id, min(m.business_date) AS date, min(m.notes) AS note,
       CAST(min(CAST(m.user_id AS text)) AS uuid) AS user_id, sum(m.total_cost) AS cost,
       COALESCE(sum(m.total_cost) FILTER (WHERE l.reason = 'opening'), 0) AS opening_cost,
       COALESCE(sum(m.total_cost) FILTER (WHERE l.reason = 'found'), 0) AS found,
       COALESCE(sum(m.total_cost) FILTER (WHERE l.reason = 'loss'), 0) AS loss,
       COALESCE(sum(m.total_cost) FILTER (WHERE l.reason IN ('damage', 'scrap', 'expiry')), 0) AS write_off
FROM stock_movements m JOIN stock_adjustment_lines l ON l.id = m.reference_line_id
WHERE m.reference_id = @id AND m.id IN @moves HAVING count(*) > 0`,
	// Undoing a count takes back its own gain or loss.
	entity.LedgerStockOpname: `
SELECT min(reference_number) AS number, ` + movedIn + ` AS branch_id, min(business_date) AS date, min(notes) AS note,
       CAST(min(CAST(user_id AS text)) AS uuid) AS user_id, sum(total_cost) AS cost,
       COALESCE(sum(total_cost) FILTER (WHERE (total_cost > 0) = (reversal_of_id IS NULL)), 0) AS found,
       COALESCE(sum(total_cost) FILTER (WHERE (total_cost < 0) = (reversal_of_id IS NULL)), 0) AS loss
FROM stock_movements WHERE reference_id = @id AND id IN @moves HAVING count(*) > 0`,
	entity.LedgerStockTransfer: `
SELECT number, dest_branch_id AS branch_id, business_date AS date, notes AS note, posted_by AS user_id FROM stock_transfers WHERE id = @id`,
	// Input VAT is credited only while the store is PKP; otherwise it is in the cost.
	entity.LedgerPurchase: `
SELECT p.number, p.branch_id, p.business_date AS date, COALESCE(s.name, '') AS note, p.posted_by AS user_id, p.total_amount AS amount,
       CASE WHEN p.tax_enabled THEN p.tax_amount ELSE 0 END AS tax,
       (SELECT COALESCE(sum(total_cost), 0) FROM stock_movements
        WHERE reference_type = 'purchase' AND reference_id = p.id AND movement_type = 'receipt') AS cost
FROM purchases p LEFT JOIN suppliers s ON s.id = p.supplier_id WHERE p.id = @id`,
	entity.LedgerPurchaseReturn: `
SELECT r.number, r.branch_id, r.business_date AS date, COALESCE(s.name, '') AS note, r.posted_by AS user_id, r.total_amount AS amount,
       r.settlement AS kind, r.refund_cash_account_id AS cash_account_id,
       (SELECT COALESCE(sum(total_cost), 0) FROM stock_movements
        WHERE reference_type = 'purchase_return' AND reference_id = r.id) AS cost
FROM purchase_returns r LEFT JOIN suppliers s ON s.id = r.supplier_id WHERE r.id = @id`,
	entity.LedgerSupplierPayment: `
SELECT p.number, p.branch_id, p.business_date AS date, COALESCE(s.name, '') AS note, p.created_by AS user_id, p.amount, p.cash_account_id
FROM supplier_payments p LEFT JOIN suppliers s ON s.id = p.supplier_id WHERE p.id = @id`,
	entity.LedgerCashTransaction: `
SELECT t.number, t.branch_id, t.business_date AS date, COALESCE(NULLIF(t.description, ''), t.payee) AS note, t.created_by AS user_id, t.type AS kind,
       t.amount, t.cash_account_id, t.to_cash_account_id, t.expense_category_id AS category_id,
       COALESCE(c.system_key, '') AS category_key, l.ledger_account_id
FROM cash_transactions t LEFT JOIN expense_categories c ON c.id = t.expense_category_id
LEFT JOIN cash_transaction_accounts l ON l.cash_transaction_id = t.id WHERE t.id = @id`,
	entity.LedgerStoreSale: `
SELECT s.number, s.branch_id, s.business_date AS date, s.buyer_name AS note, s.posted_by AS user_id, s.total_amount AS amount,
       CASE WHEN s.payment_method = 'credit' THEN s.total_amount - s.down_amount ELSE 0 END AS debt,
       s.goods_amount AS goods, s.discount_amount AS discount, s.cash_account_id,
       (SELECT COALESCE(sum(total_cost), 0) FROM stock_movements
        WHERE reference_type = 'store_sale' AND reference_id = s.id AND movement_type = 'issue') AS cost
FROM store_sales s WHERE s.id = @id`,
	// Cost is what came back to the shelf.
	entity.LedgerStoreReturn: `
SELECT r.number, r.branch_id, r.business_date AS date, r.reason AS note, r.created_by AS user_id, r.total_amount AS amount, r.cash_account_id,
       r.debt_amount AS debt, r.written_off_amount AS write_off,
       (SELECT COALESCE(sum(total_cost), 0) FROM stock_movements
        WHERE reference_type = 'store_sale_return' AND reference_id = r.id) AS cost
FROM store_sale_returns r WHERE r.id = @id`,
	entity.LedgerReceivablePayment: `
SELECT p.number, p.branch_id, p.business_date AS date, b.name AS note, p.created_by AS user_id, p.amount, p.cash_account_id
FROM receivable_payments p JOIN customers b ON b.id = p.customer_id WHERE p.id = @id`,
	entity.LedgerMarketplaceSale: `
SELECT o.number, o.branch_id, CAST(o.booked_at AT TIME ZONE 'Asia/Jakarta' AS date) AS date, s.name AS note, o.total_amount AS amount,
       o.goods_amount AS goods, o.discount_amount AS discount, -o.cogs_amount AS cost
FROM marketplace_orders o JOIN marketplace_shops s ON s.id = o.shop_id WHERE o.id = @id`,
	entity.LedgerMarketplaceSettlement: `
SELECT o.number, o.branch_id, CAST(o.settled_at AT TIME ZONE 'Asia/Jakarta' AS date) AS date, s.name AS note, o.total_amount AS amount,
       o.payout_amount AS payout, o.fee_amount AS fee, o.tax_amount AS withheld, o.voucher_amount AS voucher, o.refund_amount AS returned,
       o.affiliate_amount AS affiliate_fee, o.shipping_amount AS shipping_fee, o.ads_amount AS ads_fee, o.cash_account_id,
       (SELECT id FROM expense_categories WHERE system_key = 'marketplace_fee') AS category_id,
       (SELECT id FROM expense_categories WHERE system_key = 'marketplace_affiliate') AS affiliate_category_id,
       (SELECT id FROM expense_categories WHERE system_key = 'marketplace_shipping') AS shipping_category_id,
       (SELECT id FROM expense_categories WHERE system_key = 'ads') AS ads_category_id
FROM marketplace_orders o JOIN marketplace_shops s ON s.id = o.shop_id WHERE o.id = @id`,
	// Cost is what came back to the shelf.
	entity.LedgerMarketplaceReturn: `
SELECT o.number, r.branch_id, r.business_date AS date, r.note, r.created_by AS user_id, r.written_off_amount AS write_off,
       (SELECT COALESCE(sum(total_cost), 0) FROM stock_movements
        WHERE reference_type = 'marketplace_return' AND reference_id = r.id) AS cost
FROM marketplace_returns r JOIN marketplace_orders o ON o.id = r.order_id WHERE r.id = @id`,
	entity.LedgerCashOpening: `
SELECT a.name AS number, a.branch_id, e.business_date AS date, e.user_id, e.amount, e.cash_account_id
FROM cash_account_entries e JOIN cash_accounts a ON a.id = e.cash_account_id WHERE e.id = @id`,
	entity.LedgerSettlement: `
SELECT s.number, s.received_date AS date, CASE s.provider WHEN 'cod' THEN 'COD' ELSE INITCAP(s.provider) END AS note, s.created_by AS user_id, s.gross_amount AS amount,
       s.fee_amount AS fee, s.cash_account_id,
       (SELECT id FROM expense_categories WHERE system_key = 'gateway_fee') AS category_id
FROM clearing_settlements s WHERE s.id = @id`,
}

func (r *Repository) Facts(ctx context.Context, tx *gorm.DB, ev *entity.LedgerEvent) (*entity.LedgerFacts, error) {
	q, ok := facts[ev.Source]
	if !ok {
		return nil, fmt.Errorf("unknown ledger source %q", ev.Source)
	}
	f, err := one[entity.LedgerFacts](tx.WithContext(ctx).Raw(q, map[string]any{"id": ev.SourceID, "moves": ev.Movements}))
	if err != nil {
		return nil, err
	}
	switch ev.Source {
	case entity.LedgerOrderPayment:
		err = tx.WithContext(ctx).Raw(`
SELECT p.amount, o.branch_id, o.order_no AS memo FROM payment_orders p JOIN orders o ON o.id = p.order_id
WHERE p.payment_id = ? ORDER BY o.id`, ev.SourceID).Scan(&f.Orders).Error
	case entity.LedgerStockTransfer:
		err = tx.WithContext(ctx).Raw(`
SELECT sum(total_cost) AS amount, branch_id FROM stock_movements
WHERE reference_type = 'stock_transfer' AND reference_id = ? GROUP BY branch_id ORDER BY branch_id`, ev.SourceID).Scan(&f.Shares).Error
	case entity.LedgerSettlement:
		// clearing_shares and clearing_fees are views, not tables (migration 2026122903).
		if err = tx.WithContext(ctx).Raw("SELECT amount, branch_id FROM clearing_shares WHERE settlement_id = ? ORDER BY branch_id", ev.SourceID).
			Scan(&f.Shares).Error; err != nil {
			return nil, err
		}
		err = tx.WithContext(ctx).Raw("SELECT amount, branch_id FROM clearing_fees WHERE settlement_id = ? ORDER BY branch_id", ev.SourceID).
			Scan(&f.Fees).Error
	}
	return f, err
}

// Opening reads whole books once, when bookkeeping starts.
func (r *Repository) Opening(ctx context.Context, tx *gorm.DB) (*entity.LedgerOpening, error) {
	db := tx.WithContext(ctx)
	out := &entity.LedgerOpening{}
	if err := db.Raw("SELECT id AS cash_account_id, balance AS amount FROM cash_accounts WHERE balance <> 0 ORDER BY code").
		Scan(&out.Cash).Error; err != nil {
		return nil, err
	}
	// Deposits: what shoppers paid, less what went back and what delivered
	// orders earned.
	var sums struct{ Clearing, Inventory, GoodsInProgress, Payable, Receivable, Marketplace, CourierPayable, Deposits decimal.Decimal }
	if err := db.Raw(`
SELECT (SELECT COALESCE(sum(amount), 0) FROM payments WHERE requires_clearing AND clearing_settlement_id IS NULL)
     - (SELECT COALESCE(sum(amount), 0) FROM order_refunds WHERE via = 'gateway' AND clearing_settlement_id IS NULL) AS clearing,
       (SELECT COALESCE(round(sum(value), 2), 0) FROM stock_variant_totals
        WHERE scope_id = '00000000-0000-0000-0000-000000000000') AS inventory,
       (SELECT COALESCE(-sum(m.total_cost), 0) FROM orders o
        JOIN stock_movements m ON m.reference_type = 'order' AND m.reference_id = o.id
        WHERE o.status IN ('PAID', 'CONFIRMED', 'PROCESSING', 'SHIPPED')) AS goods_in_progress,
       (SELECT COALESCE(sum(total_amount - paid_amount), 0) FROM purchases WHERE status = 'posted') AS payable,
       (SELECT COALESCE(sum(owed_amount), 0) FROM store_sales) AS receivable,
       (SELECT COALESCE(sum(total_amount), 0) FROM marketplace_orders WHERE booked_at IS NOT NULL AND settled_at IS NULL) AS marketplace,
       (SELECT COALESCE(sum(` + courierCost + `), 0) FROM orders o WHERE o.status IN ('DELIVERED', 'COMPLETED'))
     - (SELECT COALESCE(sum(t.amount), 0) FROM cash_transactions t JOIN expense_categories c ON c.id = t.expense_category_id
        WHERE t.status = 'posted' AND c.system_key = 'courier') AS courier_payable,
       (SELECT COALESCE(sum(amount), 0) FROM payments WHERE status = 'paid')
     - (SELECT COALESCE(sum(f.amount - ` + returned + `), 0) FROM order_refunds f JOIN orders o ON o.id = f.order_id)
     - (SELECT COALESCE(sum(total), 0) FROM orders WHERE status IN ('DELIVERED', 'COMPLETED')) AS deposits`).Scan(&sums).Error; err != nil {
		return nil, err
	}
	out.Clearing, out.Inventory, out.GoodsInProgress = sums.Clearing, sums.Inventory, sums.GoodsInProgress
	out.Payable, out.Receivable, out.CourierPayable, out.Deposits = sums.Payable, sums.Receivable, sums.CourierPayable, sums.Deposits
	out.Marketplace = sums.Marketplace
	return out, nil
}

// --- Cash flow and closing --------------------------------------------------------------

func (r *Repository) CashCounterparts(ctx context.Context, p entity.Period) ([]entity.LedgerSum, error) {
	out := []entity.LedgerSum{}
	return out, r.db.WithContext(ctx).Raw(`
WITH cash AS (SELECT id FROM ledger_accounts WHERE type = 'cash_bank'),
     moved AS (SELECT DISTINCT l.journal_id FROM ledger_lines l
               WHERE l.account_id IN (SELECT id FROM cash)
                 AND l.entry_date BETWEEN CAST(? AS date) AND CAST(? AS date))
SELECT a.id AS account_id, a.code, a.name, a.name_en, a.type, sum(l.debit) AS debit, sum(l.credit) AS credit
FROM moved JOIN ledger_journals j ON j.id = moved.journal_id AND j.source <> 'opening_balance'
JOIN ledger_lines l ON l.journal_id = j.id
JOIN ledger_accounts a ON a.id = l.account_id AND a.type <> 'cash_bank'
GROUP BY a.id HAVING sum(l.debit) <> sum(l.credit) ORDER BY a.code`, p.From.Format(dateLayout), p.To.Format(dateLayout)).
		Scan(&out).Error
}

func (r *Repository) UnreconciledBanks(ctx context.Context, p entity.Period) ([]string, error) {
	out := []string{}
	return out, r.db.WithContext(ctx).Raw(`
SELECT a.name FROM cash_accounts a
WHERE a.type = 'bank' AND EXISTS (
    SELECT 1 FROM cash_account_entries e LEFT JOIN bank_reconciliations b ON b.id = e.reconciliation_id
    WHERE e.cash_account_id = a.id AND e.business_date BETWEEN CAST(? AS date) AND CAST(? AS date)
      AND b.status IS DISTINCT FROM 'completed')
ORDER BY a.code`, p.From.Format(dateLayout), p.To.Format(dateLayout)).Scan(&out).Error
}

func (r *Repository) ClearingUpTo(ctx context.Context, d time.Time) (int, decimal.Decimal, error) {
	var s struct {
		Count  int
		Amount decimal.Decimal
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT count(*) AS count, COALESCE(sum(amount), 0) AS amount
FROM payments WHERE requires_clearing AND clearing_settlement_id IS NULL AND paid_date <= CAST(? AS date)`,
		d.Format(dateLayout)).Scan(&s).Error
	return s.Count, s.Amount, err
}
