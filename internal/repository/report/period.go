package report

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

const dateLayout = "2006-01-02"

// A period's bounds on timestamp columns: midnight WIB, the end excluded.
const (
	since = `(CAST(@from AS date)::timestamp AT TIME ZONE 'Asia/Jakarta')`
	until = `((CAST(@to AS date) + 1)::timestamp AT TIME ZONE 'Asia/Jakarta')`
	dates = `BETWEEN CAST(@from AS date) AND CAST(@to AS date)`
)

// expenseRows are the period's expenses (id, amount). The gateway keeps its fee
// before paying out, and so does a marketplace: those are not in the cash book.
// clearing_fees is a view, not a table (migration 2026122903).
const expenseRows = `
      SELECT expense_category_id AS id, amount FROM cash_transactions
      WHERE status = 'posted' AND type = 'expense' AND {in branch_id} AND business_date ` + dates + `
      UNION ALL
      SELECT (SELECT id FROM expense_categories WHERE system_key = '` + entity.ExpenseGatewayFee + `'), amount
      FROM clearing_fees WHERE status = 'posted' AND {in branch_id} AND received_date ` + dates + `
      UNION ALL
      SELECT (SELECT id FROM expense_categories WHERE system_key = x.key), x.amount
      FROM marketplace_orders CROSS JOIN LATERAL (VALUES
          ('` + entity.ExpenseMarketplaceFee + `', fee_amount - affiliate_amount - shipping_amount - ads_amount),
          ('` + entity.ExpenseMarketplaceAffiliate + `', affiliate_amount), ('` + entity.ExpenseMarketplaceShipping + `', shipping_amount),
          ('` + entity.ExpenseAds + `', ads_amount)) AS x (key, amount)
      WHERE x.amount <> 0 AND {in branch_id} AND settled_at >= ` + since + ` AND settled_at < ` + until + "\n"

func args(p entity.Period) map[string]any {
	return map[string]any{"from": p.From.Format(dateLayout), "to": p.To.Format(dateLayout), "sales": salesStatuses(), "channel": ""}
}

func (r *Repository) Profit(ctx context.Context, p entity.Period) (*entity.ProfitFigures, error) {
	db, in := r.db.WithContext(ctx), args(p)
	var sales struct {
		Orders, UncostedOrders          int
		Goods, Discount, Shipping, Cogs decimal.Decimal
	}
	if err := db.Raw(scoped(ctx, `
SELECT COALESCE(sum(x.orders), 0)          AS orders,
       count(*) FILTER (WHERE x.uncosted)  AS uncosted_orders,
       COALESCE(sum(x.goods), 0)           AS goods,
       COALESCE(sum(x.discount), 0)        AS discount,
       COALESCE(sum(x.shipping), 0)        AS shipping,
       COALESCE(sum(x.cogs), 0)            AS cogs
FROM `+costedRows(since, until)+` x`), in).Scan(&sales).Error; err != nil {
		return nil, err
	}
	out := entity.ProfitFigures{Orders: sales.Orders, UncostedOrders: sales.UncostedOrders, Goods: sales.Goods,
		Discount: sales.Discount, Shipping: sales.Shipping, COGS: sales.Cogs}

	// A replacement brings the same goods back, so only money or debt counts.
	// Stock put in by hand (opening, found) is goods, not profit; opnames count both ways.
	// What came back from a buyer unfit to sell is lost.
	var other struct {
		ReturnDifference decimal.Decimal
		OtherIncome      decimal.Decimal
		CashDifference   decimal.Decimal
		StockDifference  decimal.Decimal
	}
	if err := db.Raw(scoped(ctx, `
SELECT (SELECT COALESCE(sum(total_amount - cogs_amount), 0) FROM purchase_returns
        WHERE status = 'posted' AND settlement <> 'replacement' AND {in branch_id} AND business_date `+dates+`) AS return_difference,
       (SELECT COALESCE(sum(amount), 0) FROM cash_transactions
        WHERE status = 'posted' AND type = 'other_income' AND {in branch_id} AND business_date `+dates+`) AS other_income,
       (SELECT COALESCE(sum(amount), 0) FROM cash_transactions
        WHERE status = 'posted' AND type = 'adjustment' AND {in branch_id} AND business_date `+dates+`) AS cash_difference,
       (SELECT COALESCE(sum(m.total_cost), 0) FROM stock_movements m
        LEFT JOIN stock_adjustment_lines l ON m.reference_type = 'stock_adjustment' AND l.id = m.reference_line_id
        WHERE m.business_date `+dates+` AND {at m.warehouse_id}
          AND (m.reference_type = 'stock_opname' OR m.reference_type = 'stock_adjustment' AND l.reason NOT IN ('opening', 'found')))
     + (SELECT COALESCE(sum(m.total_cost), 0) FROM orders o
        JOIN stock_movements m ON m.reference_type = 'order' AND m.reference_id = o.id
        WHERE o.paid_at IS NOT NULL AND o.status NOT IN @sales
          AND o.cancelled_at >= `+since+` AND o.cancelled_at < `+until+` AND {in o.branch_id})
     - (SELECT COALESCE(sum(written_off_amount), 0) FROM store_sale_returns
        WHERE {in branch_id} AND business_date `+dates+`)
     - (SELECT COALESCE(sum(written_off_amount), 0) FROM marketplace_returns
        WHERE {in branch_id} AND business_date `+dates+`) AS stock_difference`), in).
		Scan(&other).Error; err != nil {
		return nil, err
	}
	out.ReturnDifference, out.OtherIncome = other.ReturnDifference, other.OtherIncome
	out.CashDifference, out.StockDifference = other.CashDifference, other.StockDifference

	err := db.Raw(scoped(ctx, `
SELECT c.id AS category_id, c.name, COALESCE(c.system_key, '') AS system_key, sum(x.amount) AS amount
FROM (`+expenseRows+`) x
JOIN expense_categories c ON c.id = x.id
GROUP BY c.id
HAVING sum(x.amount) <> 0
ORDER BY amount DESC, c.sort_order, c.name`), in).Scan(&out.Expenses).Error
	return &out, err
}

func (r *Repository) StockValue(ctx context.Context) (*entity.StockValueReport, error) {
	db := r.db.WithContext(ctx)
	out := &entity.StockValueReport{}
	// Kept by triggers (RFC 0010 §14).
	if err := db.Raw(scoped(ctx, `
SELECT w.id, w.name, count(*) AS variants, sum(t.value) AS value
FROM stock_variant_totals t JOIN warehouses w ON w.id = t.scope_id
WHERE t.on_hand > 0 AND {in w.branch_id}
GROUP BY w.id
ORDER BY value DESC, w.name`)).Scan(&out.Warehouses).Error; err != nil {
		return nil, err
	}
	var rows []struct {
		entity.StockValueRow
		Uncosted int
	}
	if err := db.Raw(scoped(ctx, `
SELECT c.id, c.name, COALESCE(up.name, '') AS parent, count(*) AS variants, sum(t.value) AS value,
       count(*) FILTER (WHERE t.value = 0) AS uncosted
FROM {totals} t
JOIN product_variants v ON v.id = t.variant_id
JOIN products p ON p.id = v.product_id
JOIN categories c ON c.id = p.category_id
LEFT JOIN categories up ON up.id = c.parent_id
WHERE t.on_hand > 0
GROUP BY c.id, up.name
ORDER BY value DESC, c.name`)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out.Categories = append(out.Categories, row.StockValueRow)
		out.Total = out.Total.Add(row.Value)
		out.Variants += row.Variants
		out.Uncosted += row.Uncosted
	}
	return out, nil
}

func (r *Repository) Purchases(ctx context.Context, p entity.Period, limit int) (*entity.PurchaseReport, error) {
	db, in := r.db.WithContext(ctx), args(p)
	in["limit"] = limit + 1
	out := &entity.PurchaseReport{Period: p}
	if err := db.Raw(scoped(ctx, `
SELECT count(*) AS invoices, COALESCE(sum(subtotal_amount), 0) AS subtotal, COALESCE(sum(discount_amount), 0) AS discount,
       COALESCE(sum(shipping_amount), 0) AS shipping, COALESCE(sum(tax_amount), 0) AS tax,
       COALESCE(sum(total_amount), 0) AS total,
       COALESCE(sum(total_amount) FILTER (WHERE payment_type = 'cash'), 0) AS cash,
       COALESCE(sum(total_amount) FILTER (WHERE payment_type = 'credit'), 0) AS credit,
       (SELECT COALESCE(sum(total_amount), 0) FROM purchase_returns
        WHERE status = 'posted' AND {in branch_id} AND business_date `+dates+`) AS returns
FROM purchases WHERE status = 'posted' AND {in branch_id} AND business_date `+dates), in).Scan(&out.PurchaseTotals).Error; err != nil {
		return nil, err
	}
	if err := db.Raw(scoped(ctx, `
SELECT COALESCE(x.supplier_id::text, '') AS supplier_id, COALESCE(s.name, '') AS supplier,
       sum(x.invoices) AS invoices, sum(x.total) AS total, sum(x.returns) AS returns
FROM (SELECT supplier_id, 1 AS invoices, total_amount AS total, 0 AS returns FROM purchases
      WHERE status = 'posted' AND {in branch_id} AND business_date `+dates+`
      UNION ALL
      SELECT supplier_id, 0, 0, total_amount FROM purchase_returns
      WHERE status = 'posted' AND {in branch_id} AND business_date `+dates+`) x
LEFT JOIN suppliers s ON s.id = x.supplier_id
GROUP BY x.supplier_id, s.name
ORDER BY total DESC, returns DESC, s.name
LIMIT @limit`), in).Scan(&out.Suppliers).Error; err != nil {
		return nil, err
	}
	if len(out.Suppliers) > limit {
		out.Suppliers, out.MoreSuppliers = out.Suppliers[:limit], true
	}
	return out, nil
}

func (r *Repository) PayableAging(ctx context.Context, today time.Time) ([]entity.SupplierDebt, error) {
	var rows []entity.SupplierDebt
	err := r.db.WithContext(ctx).Raw(scoped(ctx, `
SELECT s.id AS supplier_id, s.name AS supplier, count(*) AS invoices,
       COALESCE(sum(x.debt) FILTER (WHERE x.late <= 0), 0)              AS not_due,
       COALESCE(sum(x.debt) FILTER (WHERE x.late BETWEEN 1 AND 30), 0)  AS to30,
       COALESCE(sum(x.debt) FILTER (WHERE x.late BETWEEN 31 AND 60), 0) AS to60,
       COALESCE(sum(x.debt) FILTER (WHERE x.late BETWEEN 61 AND 90), 0) AS to90,
       COALESCE(sum(x.debt) FILTER (WHERE x.late > 90), 0)              AS over90
FROM (SELECT supplier_id, total_amount - paid_amount AS debt,
             COALESCE(CAST(? AS date) - due_date, 0) AS late
      FROM purchases WHERE status = 'posted' AND paid_amount < total_amount AND {in branch_id}) x
JOIN suppliers s ON s.id = x.supplier_id
GROUP BY s.id
ORDER BY sum(x.debt) DESC, s.name`), today.Format(dateLayout)).Scan(&rows).Error
	return rows, err
}

func (r *Repository) GatewayFees(ctx context.Context, p entity.Period) ([]entity.ChannelFees, error) {
	var rows []entity.ChannelFees
	err := r.db.WithContext(ctx).Raw(`
SELECT c.id AS channel_id, c.provider, c.label AS channel, COALESCE(g.received, 0) AS received,
       COALESCE(g.received_amount, 0) AS received_amount, COALESCE(s.payments, 0) AS payments,
       COALESCE(s.gross, 0) AS gross, COALESCE(s.fee, 0) AS fee, COALESCE(w.waiting, 0) AS waiting
FROM payment_channels c
LEFT JOIN (SELECT channel_id, count(*) AS received, sum(amount) AS received_amount FROM payments
           WHERE status = 'paid' AND paid_date `+dates+` GROUP BY 1) g ON g.channel_id = c.id
LEFT JOIN (SELECT l.channel_id, count(l.payment_id) AS payments, sum(l.amount) AS gross,
                  sum(l.amount * s.fee_amount / s.gross_amount) AS fee
           FROM clearing_settlements s JOIN clearing_settlement_lines l ON l.settlement_id = s.id
           WHERE s.status = 'posted' AND s.received_date `+dates+` GROUP BY 1) s ON s.channel_id = c.id
LEFT JOIN (SELECT channel_id, sum(amount) AS waiting
           FROM (SELECT channel_id, amount FROM payments
                 WHERE requires_clearing AND clearing_settlement_id IS NULL AND status = 'paid'
                 UNION ALL
                 SELECT channel_id, -amount FROM order_refunds
                 WHERE via = 'gateway' AND clearing_settlement_id IS NULL) x
           GROUP BY 1) w ON w.channel_id = c.id
WHERE g.channel_id IS NOT NULL OR s.channel_id IS NOT NULL OR w.waiting <> 0
ORDER BY fee DESC, gross DESC, received_amount DESC, c.provider, c.label`, args(p)).Scan(&rows).Error
	return rows, err
}
