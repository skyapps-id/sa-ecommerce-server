package report

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/repository/model"
)

// tableDef is a report that is one query (RFC 0014 §6). The query may use the
// named arguments of args, @group and @tax, and must return every column; its
// other columns are only for sorting.
type tableDef struct {
	columns  []entity.ReportColumn
	query    string
	order    string
	snapshot bool
	grouped  bool
}

func col(key string, t entity.ReportColumnType) entity.ReportColumn {
	return entity.ReportColumn{Key: key, Type: t}
}

func sum(key string, t entity.ReportColumnType) entity.ReportColumn {
	return entity.ReportColumn{Key: key, Type: t, Total: true}
}

const (
	// sold: orders o paid in the period and not cancelled.
	sold = ` o.status IN @sales AND o.paid_at >= ` + since + ` AND o.paid_at < ` + until + ` `
	// allWarehouses is the stock_variant_totals scope that sums every warehouse.
	allWarehouses = `'00000000-0000-0000-0000-000000000000'`
	variantName   = `p.name || COALESCE(' · ' || NULLIF(` + model.VariantLabelSQL + `, ''), '')`
	itemName      = `i.product_name || COALESCE(' · ' || NULLIF(i.variant_label, ''), '')`
	// itemDiscount is d.off, what promotions took off item i (RFC 0018).
	itemDiscount = `
JOIN LATERAL (SELECT COALESCE(sum(amount), 0) AS off FROM order_item_discounts WHERE order_item_id = i.id) d ON true`
	// beforeTax takes the VAT out of a price x: beforeTax + "(x)" + afterTax.
	beforeTax = `round(100 * (`
	afterTax  = `) / (100 + CAST(@tax AS numeric)))`
)

var tables = map[string]tableDef{
	// --- Sales ---
	"sales-summary": {grouped: true, order: "period DESC",
		columns: []entity.ReportColumn{col("period", entity.ColPeriod), sum("orders", entity.ColInt), sum("items", entity.ColInt),
			sum("goods", entity.ColMoney), sum("discount", entity.ColMoney), sum("shipping", entity.ColMoney),
			sum("total", entity.ColMoney), sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT date_trunc(CAST(@group AS text), o.paid_at AT TIME ZONE 'Asia/Jakarta')::date AS period, count(*) AS orders,
       COALESCE(sum(i.units), 0) AS items, sum(o.subtotal) AS goods, sum(o.discount) AS discount,
       sum(o.shipping_cost) AS shipping, sum(o.total) AS total, round(COALESCE(sum(i.cogs), 0)) AS cogs,
       ` + beforeTax + `sum(o.subtotal - o.discount)` + afterTax + ` - round(COALESCE(sum(i.cogs), 0)) AS gross_profit
FROM orders o
LEFT JOIN LATERAL (SELECT sum(quantity) AS units, sum(cogs_amount) AS cogs FROM order_items WHERE order_id = o.id) i ON true
WHERE` + sold + `GROUP BY 1`},

	"sales-transactions": {order: "paid_at DESC, order_no",
		columns: []entity.ReportColumn{col("order_no", entity.ColOrder), col("paid_at", entity.ColDateTime),
			col("customer", entity.ColText), col("status", entity.ColStatus), sum("goods", entity.ColMoney),
			sum("discount", entity.ColMoney), sum("shipping", entity.ColMoney), sum("total", entity.ColMoney)},
		query: `
SELECT o.order_no, o.paid_at, o.contact_name AS customer, o.status, o.subtotal AS goods, o.discount,
       o.shipping_cost AS shipping, o.total
FROM orders o WHERE` + sold},

	"sales-by-product": {order: "sales DESC, product, sku",
		columns: []entity.ReportColumn{col("product", entity.ColText), col("sku", entity.ColText), sum("items", entity.ColInt),
			col("orders", entity.ColInt), sum("sales", entity.ColMoney), sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT (array_agg(` + itemName + ` ORDER BY o.paid_at DESC))[1] AS product, (array_agg(i.sku ORDER BY o.paid_at DESC))[1] AS sku,
       sum(i.quantity) AS items, count(DISTINCT o.id) AS orders, sum(i.line_total - d.off) AS sales,
       round(COALESCE(sum(i.cogs_amount), 0)) AS cogs,
       ` + beforeTax + `sum(i.line_total - d.off)` + afterTax + ` - round(COALESCE(sum(i.cogs_amount), 0)) AS gross_profit
FROM orders o JOIN order_items i ON i.order_id = o.id` + itemDiscount + `
WHERE` + sold + `GROUP BY COALESCE(i.variant_id::text, i.sku)`},

	"sales-by-category": {order: "sales DESC, category",
		columns: []entity.ReportColumn{col("category", entity.ColText), col("parent", entity.ColText), sum("items", entity.ColInt),
			sum("sales", entity.ColMoney), sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT COALESCE(c.name, '') AS category, COALESCE(up.name, '') AS parent, sum(i.quantity) AS items, sum(i.line_total - d.off) AS sales,
       round(COALESCE(sum(i.cogs_amount), 0)) AS cogs,
       ` + beforeTax + `sum(i.line_total - d.off)` + afterTax + ` - round(COALESCE(sum(i.cogs_amount), 0)) AS gross_profit
FROM orders o JOIN order_items i ON i.order_id = o.id` + itemDiscount + `
LEFT JOIN products p ON p.id = i.product_id
LEFT JOIN categories c ON c.id = p.category_id
LEFT JOIN categories up ON up.id = c.parent_id
WHERE` + sold + `GROUP BY c.id, up.name`},

	"sales-by-hour": {order: "hour",
		columns: []entity.ReportColumn{col("hour", entity.ColText), sum("orders", entity.ColInt), sum("total", entity.ColMoney)},
		query: `
SELECT to_char(o.paid_at AT TIME ZONE 'Asia/Jakarta', 'HH24":00–"HH24":59"') AS hour, count(*) AS orders, sum(o.total) AS total
FROM orders o WHERE` + sold + `GROUP BY 1`},

	"sales-by-method": {order: "total DESC, provider, method",
		columns: []entity.ReportColumn{col("provider", entity.ColProvider), col("method", entity.ColText), sum("payments", entity.ColInt),
			sum("amount", entity.ColMoney), sum("refunds", entity.ColMoney), sum("total", entity.ColMoney)},
		query: `
SELECT x.provider, COALESCE(c.label, max(x.method), '') AS method, sum(x.n) AS payments, sum(x.amount) AS amount,
       sum(x.refund) AS refunds, sum(x.amount - x.refund) AS total
FROM (SELECT provider, channel_id, method, 1 AS n, amount, 0 AS refund FROM payments WHERE status = 'paid' AND paid_date ` + dates + `
      UNION ALL
      SELECT p.provider, p.channel_id, p.method, 0, 0, r.amount FROM order_refunds r JOIN payments p ON p.id = r.payment_id
      WHERE r.refund_date ` + dates + `) x
LEFT JOIN payment_channels c ON c.id = x.channel_id
GROUP BY x.provider, x.channel_id, c.label`},

	"sales-by-courier": {order: "orders DESC, courier, service",
		columns: []entity.ReportColumn{col("courier", entity.ColText), col("service", entity.ColText), sum("orders", entity.ColInt),
			sum("shipping", entity.ColMoney), sum("goods", entity.ColMoney)},
		query: `
SELECT o.courier_name AS courier, o.service_name AS service, count(*) AS orders, sum(o.shipping_cost) AS shipping, sum(o.subtotal) AS goods
FROM orders o WHERE` + sold + `GROUP BY 1, 2`},

	"sales-by-region": {order: "total DESC, province, city",
		columns: []entity.ReportColumn{col("province", entity.ColText), col("city", entity.ColText), sum("orders", entity.ColInt),
			sum("shipping", entity.ColMoney), sum("total", entity.ColMoney)},
		query: `
SELECT COALESCE(o.shipping_address->>'province', '') AS province, COALESCE(o.shipping_address->>'city', '') AS city,
       count(*) AS orders, sum(o.shipping_cost) AS shipping, sum(o.total) AS total
FROM orders o WHERE` + sold + `GROUP BY 1, 2`},

	"sales-flash": {order: "starts_at DESC, sales DESC, product",
		columns: []entity.ReportColumn{col("flash_sale", entity.ColText), col("product", entity.ColText), col("sku", entity.ColText),
			sum("items", entity.ColInt), sum("sales", entity.ColMoney), sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT COALESCE(f.title, '') AS flash_sale, f.starts_at, max(` + itemName + `) AS product, max(i.sku) AS sku, sum(i.quantity) AS items,
       sum(i.line_total) AS sales, round(COALESCE(sum(i.cogs_amount), 0)) AS cogs,
       ` + beforeTax + `sum(i.line_total)` + afterTax + ` - round(COALESCE(sum(i.cogs_amount), 0)) AS gross_profit
FROM orders o JOIN order_items i ON i.order_id = o.id AND i.flash_sale_item_id IS NOT NULL
LEFT JOIN flash_sale_items s ON s.id = i.flash_sale_item_id
LEFT JOIN flash_sales f ON f.id = s.flash_sale_id
WHERE` + sold + `GROUP BY i.flash_sale_item_id, f.id`},

	"sales-promotions": {order: "discount + shipping_discount DESC, promotion, code",
		columns: []entity.ReportColumn{col("promotion", entity.ColText), col("code", entity.ColText), col("orders", entity.ColInt),
			sum("discount", entity.ColMoney), sum("shipping_discount", entity.ColMoney), col("sales", entity.ColMoney)},
		query: `
SELECT p.name AS promotion, op.code, count(*) AS orders, sum(op.discount) AS discount, sum(op.shipping_discount) AS shipping_discount,
       sum(o.subtotal - o.discount) AS sales
FROM orders o JOIN order_promotions op ON op.order_id = o.id JOIN promotions p ON p.id = op.promotion_id
WHERE` + sold + `GROUP BY p.id, op.code`},

	// Only orders that were paid: the others never moved money.
	"sales-cancelled": {order: "cancelled_at DESC, order_no",
		columns: []entity.ReportColumn{col("order_no", entity.ColOrder), col("cancelled_at", entity.ColDateTime),
			col("customer", entity.ColText), col("reason", entity.ColText), sum("total", entity.ColMoney),
			sum("refunded", entity.ColMoney)},
		query: `
SELECT o.order_no, o.cancelled_at, o.contact_name AS customer, COALESCE(o.cancel_reason, '') AS reason, o.total,
       COALESCE((SELECT sum(amount) FROM order_refunds WHERE order_id = o.id), 0) AS refunded
FROM orders o
WHERE o.paid_at IS NOT NULL AND o.cancelled_at IS NOT NULL AND o.cancelled_at >= ` + since + ` AND o.cancelled_at < ` + until},

	// A guest order counts for the customer with the same email.
	"top-customers": {order: "total DESC, customer",
		columns: []entity.ReportColumn{col("customer", entity.ColText), col("email", entity.ColText), sum("orders", entity.ColInt),
			sum("total", entity.ColMoney), col("last_order", entity.ColDateTime)},
		query: `
SELECT (array_agg(o.contact_name ORDER BY o.paid_at DESC))[1] AS customer, (array_agg(o.email ORDER BY o.paid_at DESC))[1] AS email,
       count(*) AS orders, sum(o.total) AS total, max(o.paid_at) AS last_order
FROM orders o LEFT JOIN customers m ON o.customer_id IS NULL AND m.email = lower(o.email)
WHERE` + sold + `GROUP BY COALESCE(o.customer_id::text, m.id::text, lower(o.email))`},

	// --- Finance ---
	"payments": {order: "paid_at DESC, order_no",
		columns: []entity.ReportColumn{col("paid_at", entity.ColDateTime), col("order_no", entity.ColOrder), col("provider", entity.ColProvider),
			col("method", entity.ColText), col("reference", entity.ColText), col("payout", entity.ColPayout),
			col("payout_no", entity.ColText), sum("amount", entity.ColMoney)},
		query: `
SELECT p.paid_at, o.order_no, p.provider, COALESCE(c.label, p.method, '') AS method, COALESCE(p.provider_ref, '') AS reference,
       CASE WHEN NOT p.requires_clearing THEN 'direct' WHEN s.id IS NULL THEN 'waiting' ELSE 'paid_out' END AS payout,
       COALESCE(s.number, '') AS payout_no, p.amount
FROM payments p JOIN orders o ON o.id = p.order_id
LEFT JOIN payment_channels c ON c.id = p.channel_id
LEFT JOIN clearing_settlements s ON s.id = p.clearing_settlement_id
WHERE p.status = 'paid' AND p.paid_date ` + dates},

	"cash-book": {order: "date DESC, occurred_at DESC, id",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("account", entity.ColText), col("kind", entity.ColCashKind),
			col("number", entity.ColText), col("notes", entity.ColText), sum("cash_in", entity.ColMoney), sum("cash_out", entity.ColMoney)},
		query: `
SELECT e.business_date AS date, e.occurred_at, e.id, a.name AS account, e.entry_type AS kind, COALESCE(e.reference_number, '') AS number,
       COALESCE(e.notes, '') AS notes, greatest(e.amount, 0) AS cash_in, greatest(-e.amount, 0) AS cash_out
FROM cash_account_entries e JOIN cash_accounts a ON a.id = e.cash_account_id
WHERE e.business_date ` + dates},

	// Moving money between own accounts is not cash in or out.
	"cash-flow": {order: "net DESC, kind",
		columns: []entity.ReportColumn{col("kind", entity.ColCashKind), sum("cash_in", entity.ColMoney),
			sum("cash_out", entity.ColMoney), sum("net", entity.ColMoney)},
		query: `
SELECT entry_type AS kind, COALESCE(sum(amount) FILTER (WHERE amount > 0), 0) AS cash_in,
       COALESCE(-sum(amount) FILTER (WHERE amount < 0), 0) AS cash_out, sum(amount) AS net
FROM cash_account_entries
WHERE entry_type NOT IN ('transfer_in', 'transfer_out') AND business_date ` + dates + `
GROUP BY entry_type`},

	"expenses": {order: "amount DESC, category",
		columns: []entity.ReportColumn{col("category", entity.ColText), sum("entries", entity.ColInt), sum("amount", entity.ColMoney)},
		query: `
SELECT c.name AS category, count(*) AS entries, sum(x.amount) AS amount FROM (` + expenseRows + `) x
JOIN expense_categories c ON c.id = x.id
GROUP BY c.id HAVING sum(x.amount) <> 0`},

	"tax-vat": {order: "month DESC",
		columns: []entity.ReportColumn{col("month", entity.ColPeriod), sum("sales_base", entity.ColMoney), sum("output_tax", entity.ColMoney),
			sum("purchase_base", entity.ColMoney), sum("input_tax", entity.ColMoney), sum("tax_due", entity.ColMoney)},
		query: `
SELECT month, sum(sales) - sum(output_tax) AS sales_base, sum(output_tax) AS output_tax, sum(base) AS purchase_base,
       sum(input_tax) AS input_tax, sum(output_tax) - sum(input_tax) AS tax_due
FROM (SELECT date_trunc('month', o.paid_at AT TIME ZONE 'Asia/Jakarta')::date AS month, sum(o.subtotal - o.discount) AS sales,
             sum(o.subtotal - o.discount) - ` + beforeTax + `sum(o.subtotal - o.discount)` + afterTax + ` AS output_tax, 0 AS base, 0 AS input_tax
      FROM orders o WHERE` + sold + `GROUP BY 1
      UNION ALL
      SELECT date_trunc('month', business_date)::date, 0, 0, sum(total_amount - tax_amount), sum(tax_amount)
      FROM purchases WHERE status = 'posted' AND tax_enabled AND tax_amount > 0 AND business_date ` + dates + ` GROUP BY 1) x
GROUP BY month`},

	// --- Stock ---
	"stock-low": {snapshot: true, order: "available, product, sku",
		columns: []entity.ReportColumn{col("product", entity.ColText), col("sku", entity.ColText), col("on_hand", entity.ColQty),
			col("reserved", entity.ColQty), col("available", entity.ColQty), col("minimum", entity.ColQty), col("unit", entity.ColText)},
		query: `
SELECT * FROM (
    SELECT ` + variantName + ` AS product, v.sku, COALESCE(t.on_hand, 0) AS on_hand, COALESCE(t.reserved, 0) AS reserved,
           COALESCE(t.on_hand - t.reserved, 0) AS available, COALESCE(p.min_stock_qty, stock_low_threshold()) AS minimum, u.code AS unit
    FROM product_variants v JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
    LEFT JOIN stock_variant_totals t ON t.variant_id = v.id AND t.scope_id = ` + allWarehouses + `
    WHERE v.is_active AND p.status = 'active') x
WHERE available <= minimum`},

	// Moves between warehouses do not change the total. The closing stock is
	// today's less what moved after the period, so old movements are not read.
	"stock-movements": {order: "product, sku",
		columns: []entity.ReportColumn{col("product", entity.ColText), col("sku", entity.ColText), col("opening", entity.ColQty),
			col("qty_in", entity.ColQty), col("qty_out", entity.ColQty), col("closing", entity.ColQty), col("unit", entity.ColText)},
		query: `
SELECT ` + variantName + ` AS product, v.sku, COALESCE(t.on_hand, 0) - x.later - x.qty_in + x.qty_out AS opening, x.qty_in, x.qty_out,
       COALESCE(t.on_hand, 0) - x.later AS closing, u.code AS unit
FROM (SELECT variant_id,
             COALESCE(sum(qty_base) FILTER (WHERE qty_base > 0 AND business_date <= CAST(@to AS date)), 0) AS qty_in,
             COALESCE(-sum(qty_base) FILTER (WHERE qty_base < 0 AND business_date <= CAST(@to AS date)), 0) AS qty_out,
             COALESCE(sum(qty_base) FILTER (WHERE business_date > CAST(@to AS date)), 0) AS later
      FROM stock_movements
      WHERE business_date >= CAST(@from AS date) AND movement_type NOT IN ('transfer_in', 'transfer_out')
      GROUP BY variant_id
      HAVING bool_or(business_date <= CAST(@to AS date))) x
JOIN product_variants v ON v.id = x.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
LEFT JOIN stock_variant_totals t ON t.variant_id = v.id AND t.scope_id = ` + allWarehouses},

	"stock-slow": {order: "value DESC, on_hand DESC, product, sku",
		columns: []entity.ReportColumn{col("product", entity.ColText), col("sku", entity.ColText), col("last_sold", entity.ColDateTime),
			col("on_hand", entity.ColQty), col("unit", entity.ColText), sum("value", entity.ColMoney)},
		query: `
SELECT ` + variantName + ` AS product, v.sku, t.on_hand, u.code AS unit, round(t.value) AS value,
       (SELECT max(o.paid_at) FROM order_items i JOIN orders o ON o.id = i.order_id
        WHERE i.variant_id = v.id AND o.status IN @sales) AS last_sold
FROM stock_variant_totals t
JOIN product_variants v ON v.id = t.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
WHERE t.scope_id = ` + allWarehouses + ` AND t.on_hand > 0
  AND v.id NOT IN (SELECT i.variant_id FROM orders o JOIN order_items i ON i.order_id = o.id WHERE i.variant_id IS NOT NULL AND` + sold + `)`},

	"stock-expiry": {snapshot: true, order: "expiry, product, batch, warehouse",
		columns: []entity.ReportColumn{col("expiry", entity.ColDate), col("days_left", entity.ColInt), col("product", entity.ColText),
			col("sku", entity.ColText), col("batch", entity.ColText), col("warehouse", entity.ColText), col("on_hand", entity.ColQty),
			col("unit", entity.ColText), sum("value", entity.ColMoney)},
		query: `
SELECT sb.expiry_date AS expiry, sb.expiry_date - CAST(@today AS date) AS days_left, ` + variantName + ` AS product, v.sku,
       sb.batch_code AS batch, w.name AS warehouse, b.qty_on_hand AS on_hand, u.code AS unit, round(b.qty_on_hand * b.avg_cost) AS value
FROM stock_batches sb JOIN stock_balances b ON b.batch_id = sb.id AND b.qty_on_hand > 0
JOIN warehouses w ON w.id = b.warehouse_id
JOIN product_variants v ON v.id = b.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
WHERE sb.expiry_date <= CAST(@today AS date) + 90`},

	"stock-opname": {order: "date DESC, number, product, sku",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("number", entity.ColText), col("warehouse", entity.ColText),
			col("product", entity.ColText), col("sku", entity.ColText), col("system", entity.ColQty), col("counted", entity.ColQty),
			col("difference", entity.ColQty), sum("value", entity.ColMoney)},
		query: `
SELECT d.business_date AS date, d.number, w.name AS warehouse, ` + variantName + ` AS product, v.sku, l.system_qty AS system,
       l.counted_qty AS counted, l.diff_qty AS difference,
       round(COALESCE((SELECT sum(total_cost) FROM stock_movements
                       WHERE reference_type = 'stock_opname' AND reference_id = d.id AND reference_line_id = l.id), 0)) AS value
FROM stock_opnames d JOIN stock_opname_lines l ON l.stock_opname_id = d.id AND l.diff_qty <> 0
JOIN warehouses w ON w.id = d.warehouse_id
JOIN product_variants v ON v.id = l.variant_id JOIN products p ON p.id = v.product_id
WHERE d.status = 'posted' AND d.business_date ` + dates},

	// --- Purchases ---
	"purchases-by-product": {order: "amount DESC, product, sku",
		columns: []entity.ReportColumn{col("product", entity.ColText), col("sku", entity.ColText), col("bought", entity.ColQty),
			col("returned", entity.ColQty), col("unit", entity.ColText), sum("amount", entity.ColMoney), col("average_cost", entity.ColMoney)},
		query: `
SELECT ` + variantName + ` AS product, v.sku, x.bought, x.returned, u.code AS unit, x.amount,
       CASE WHEN x.bought > 0 THEN round(x.cost / x.bought) ELSE 0 END AS average_cost
FROM (SELECT variant_id, sum(bought) AS bought, sum(returned) AS returned, sum(amount) AS amount, sum(bought * unit_cost) AS cost
      FROM (SELECT l.variant_id, (l.qty + l.bonus_qty) * l.factor AS bought, 0 AS returned, l.line_amount AS amount, COALESCE(l.unit_cost_base, 0) AS unit_cost
            FROM purchases d JOIN purchase_lines l ON l.purchase_id = d.id
            WHERE d.status = 'posted' AND d.business_date ` + dates + `
            UNION ALL
            SELECT l.variant_id, 0, l.qty * l.factor, 0, 0
            FROM purchase_returns d JOIN purchase_return_lines l ON l.purchase_return_id = d.id
            WHERE d.status = 'posted' AND d.business_date ` + dates + `) y
      GROUP BY variant_id) x
JOIN product_variants v ON v.id = x.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id`},
}

// Table runs a table report; nil when there is no report with this code.
func (r *Repository) Table(ctx context.Context, code string, q entity.TableQuery) (*entity.TableReport, error) {
	def, ok := tables[code]
	if !ok {
		return nil, nil
	}
	in := args(q.Period)
	in["group"], in["tax"], in["today"] = q.Group, q.TaxRate, q.Today.Format(dateLayout)
	in["limit"], in["offset"] = entity.ReportPageSize+1, (q.Page-1)*entity.ReportPageSize

	out := &entity.TableReport{Code: code, Period: q.Period, Snapshot: def.snapshot, Grouped: def.grouped, Group: q.Group,
		Columns: def.columns, Page: q.Page, Totals: map[string]string{}, Rows: []map[string]string{}}
	var shown, totals []string
	var totalKeys []string
	for i, c := range def.columns {
		text := c.Key + `::text`
		if c.Type == entity.ColDateTime {
			text = `to_char(` + c.Key + ` AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`
		}
		// Named, or ORDER BY would sort this text instead of the column.
		shown = append(shown, text+` AS c`+strconv.Itoa(i))
		if c.Total {
			totals = append(totals, `COALESCE(sum(`+c.Key+`), 0)::text`)
			totalKeys = append(totalKeys, c.Key)
		}
	}
	db := r.db.WithContext(ctx)
	with := "WITH q AS (" + def.query + "\n) SELECT "
	rows, err := db.Raw(with+strings.Join(shown, ", ")+" FROM q ORDER BY "+def.order+" LIMIT @limit OFFSET @offset", in).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		vals, err := scanText(rows, len(def.columns))
		if err != nil {
			return nil, err
		}
		row := make(map[string]string, len(vals))
		for i, c := range def.columns {
			row[c.Key] = vals[i]
		}
		out.Rows = append(out.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out.Rows) > entity.ReportPageSize {
		out.Rows, out.HasMore = out.Rows[:entity.ReportPageSize], true
	}

	if len(totals) == 0 {
		return out, nil
	}
	sums, err := db.Raw(with+strings.Join(totals, ", ")+" FROM q", in).Rows()
	if err != nil {
		return nil, err
	}
	defer func() { _ = sums.Close() }()
	if sums.Next() {
		vals, err := scanText(sums, len(totals))
		if err != nil {
			return nil, err
		}
		for i, k := range totalKeys {
			out.Totals[k] = vals[i]
		}
	}
	return out, sums.Err()
}

func scanText(rows *sql.Rows, n int) ([]string, error) {
	vals, dst := make([]sql.NullString, n), make([]any, n)
	for i := range vals {
		dst[i] = &vals[i]
	}
	if err := rows.Scan(dst...); err != nil {
		return nil, err
	}
	out := make([]string, n)
	for i, v := range vals {
		out[i] = v.String
	}
	return out, nil
}
