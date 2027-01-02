package report

// Sales come from online orders, sales in a store, orders of a marketplace and
// what came back (RFC 0014 §8). Returns are negative rows on the day of the
// return; they count as no sale. A marketplace order is sold when its goods
// leave; money given back and the seller's vouchers follow when it is settled
// (RFC 0031). @channel keeps to one of them, ” gives all.
const (
	online   = ` AND CAST(@channel AS text) IN ('', 'online') `
	inStore  = ` AND CAST(@channel AS text) IN ('', 'store') `
	onShopee = ` AND CAST(@channel AS text) IN ('', 'shopee') `
)

// marketBetween is the marketplace's rows in [from, to): orders sent, orders
// settled for less than they were sold for, and goods that came back.
func marketBetween(from, to string) (orders, settled, returns string) {
	return ` m.booked_at >= ` + from + ` AND m.booked_at < ` + to + ` AND {in m.branch_id}` + onShopee,
		` m.refund_amount + m.voucher_amount > 0 AND m.settled_at >= ` + from + ` AND m.settled_at < ` + to + ` AND {in m.branch_id}` + onShopee,
		` r.created_at >= ` + from + ` AND r.created_at < ` + to + ` AND {in r.branch_id}` + onShopee
}

// soldBetween is the three sources' rows in [from, to).
func soldBetween(from, to string) (orders, sales, returns string) {
	return ` o.status IN @sales AND o.paid_at >= ` + from + ` AND o.paid_at < ` + to + ` AND {in o.branch_id}` + online,
		` s.status = 'posted' AND s.sold_at >= ` + from + ` AND s.sold_at < ` + to + ` AND {in s.branch_id}` + inStore,
		` r.created_at >= ` + from + ` AND r.created_at < ` + to + ` AND {in r.branch_id}` + inStore
}

// salesRows is one row per sale: channel, number, sold_at, customer, status,
// orders, goods, discount, shipping, total.
func salesRows(from, to string) string {
	orders, sales, returns := soldBetween(from, to)
	sent, settled, _ := marketBetween(from, to)
	return `(
      SELECT 'online' AS channel, o.order_no AS number, o.paid_at AS sold_at, o.contact_name AS customer, o.status::text AS status,
             1 AS orders, o.subtotal AS goods, o.discount, o.shipping_cost AS shipping, o.total
      FROM orders o WHERE` + orders + `
      UNION ALL
      SELECT 'store', s.number, s.sold_at, s.buyer_name, '', 1, s.goods_amount, s.discount_amount, 0, s.total_amount
      FROM store_sales s WHERE` + sales + `
      UNION ALL
      SELECT 'store_return', r.number, r.created_at, s.buyer_name, '', 0, -r.total_amount, 0, 0, -r.total_amount
      FROM store_sale_returns r JOIN store_sales s ON s.id = r.store_sale_id WHERE` + returns + `
      UNION ALL
      SELECT 'shopee', m.number, m.booked_at, m.buyer, '', 1, m.goods_amount, m.discount_amount, 0, m.total_amount
      FROM marketplace_orders m WHERE` + sent + `
      UNION ALL
      SELECT 'shopee_return', m.number, m.settled_at, m.buyer, '', 0, -m.refund_amount, m.voucher_amount, 0, -m.refund_amount - m.voucher_amount
      FROM marketplace_orders m WHERE` + settled + `)`
}

// costedRows is salesRows with the units and cost of each: sold_at, orders,
// goods, discount, shipping, total, units, cogs, uncosted, branch_id.
func costedRows(from, to string) string {
	orders, sales, returns := soldBetween(from, to)
	sent, settled, back := marketBetween(from, to)
	return `(
      SELECT o.paid_at AS sold_at, 1 AS orders, o.subtotal AS goods, o.discount, o.shipping_cost AS shipping, o.total,
             i.units, i.cogs, COALESCE(i.uncosted, false) AS uncosted, o.branch_id
      FROM orders o
      LEFT JOIN LATERAL (SELECT sum(quantity) AS units, sum(cogs_amount) AS cogs, bool_or(COALESCE(cogs_amount, 0) = 0) AS uncosted
                         FROM order_items WHERE order_id = o.id) i ON true
      WHERE` + orders + `
      UNION ALL
      SELECT s.sold_at, 1, s.goods_amount, s.discount_amount, 0, s.total_amount, i.units, s.cogs_amount, COALESCE(i.uncosted, false), s.branch_id
      FROM store_sales s
      LEFT JOIN LATERAL (SELECT sum(qty * factor) AS units, bool_or(cogs_amount = 0) AS uncosted
                         FROM store_sale_lines WHERE store_sale_id = s.id) i ON true
      WHERE` + sales + `
      UNION ALL
      SELECT r.created_at, 0, -r.total_amount, 0, 0, -r.total_amount, -i.units, -r.cogs_amount, false, r.branch_id
      FROM store_sale_returns r
      LEFT JOIN LATERAL (SELECT sum(x.qty * l.factor) AS units FROM store_sale_return_lines x
                         JOIN store_sale_lines l ON l.id = x.store_sale_line_id WHERE x.store_sale_return_id = r.id) i ON true
      WHERE` + returns + `
      UNION ALL
      SELECT m.booked_at, 1, m.goods_amount, m.discount_amount, 0, m.total_amount, i.units, m.cogs_amount, COALESCE(i.uncosted, false), m.branch_id
      FROM marketplace_orders m
      LEFT JOIN LATERAL (SELECT sum(qty) AS units, bool_or(cogs_amount = 0) AS uncosted
                         FROM marketplace_order_lines WHERE order_id = m.id) i ON true
      WHERE` + sent + `
      UNION ALL
      SELECT m.settled_at, 0, -m.refund_amount, m.voucher_amount, 0, -m.refund_amount - m.voucher_amount, 0, 0, false, m.branch_id
      FROM marketplace_orders m WHERE` + settled + `
      UNION ALL
      SELECT r.created_at, 0, 0, 0, 0, 0, -(SELECT sum(qty) FROM marketplace_return_lines WHERE return_id = r.id), -r.cogs_amount, false, r.branch_id
      FROM marketplace_returns r WHERE` + back + `)`
}

// itemRows is one row per item sold, in base units and after discounts:
// sale_id (null for a return), sold_at, product_id, variant_id, name, label,
// slug, sku, image_url, qty, sales, cogs.
func itemRows(from, to string) string {
	orders, sales, returns := soldBetween(from, to)
	sent, settled, back := marketBetween(from, to)
	return `(
      SELECT o.id AS sale_id, o.paid_at AS sold_at, i.product_id, i.variant_id, i.product_name AS name, ` + itemName + ` AS label,
             i.product_slug AS slug, i.sku, i.image_url, i.quantity::numeric AS qty, i.line_total - d.off AS sales, i.cogs_amount AS cogs
      FROM orders o JOIN order_items i ON i.order_id = o.id` + itemDiscount + `
      WHERE` + orders + `
      UNION ALL
      SELECT x.sale_id, x.sold_at, p.id, v.id, p.name, ` + variantName + `, p.slug, v.sku, NULL, x.qty, x.sales, x.cogs
      FROM (SELECT s.id AS sale_id, s.sold_at, l.variant_id, l.qty * l.factor AS qty, l.line_amount AS sales, l.cogs_amount AS cogs
            FROM store_sales s JOIN store_sale_lines l ON l.store_sale_id = s.id WHERE` + sales + `
            UNION ALL
            SELECT NULL, r.created_at, l.variant_id, -b.qty * l.factor, -b.line_amount, -b.cogs_amount
            FROM store_sale_returns r JOIN store_sale_return_lines b ON b.store_sale_return_id = r.id
            JOIN store_sale_lines l ON l.id = b.store_sale_line_id WHERE` + returns + `
            UNION ALL
            SELECT m.id, m.booked_at, l.variant_id, l.qty, l.line_amount, l.cogs_amount
            FROM marketplace_orders m JOIN marketplace_order_lines l ON l.order_id = m.id WHERE` + sent + `
            UNION ALL
            SELECT NULL, m.settled_at, l.variant_id, 0, -round((m.refund_amount + m.voucher_amount) * l.line_amount / NULLIF(m.total_amount, 0)), 0
            FROM marketplace_orders m JOIN marketplace_order_lines l ON l.order_id = m.id WHERE` + settled + `
            UNION ALL
            SELECT NULL, r.created_at, l.variant_id, -b.qty, 0, -b.cogs_amount
            FROM marketplace_returns r JOIN marketplace_return_lines b ON b.return_id = r.id
            JOIN marketplace_order_lines l ON l.id = b.line_id WHERE` + back + `) x
      JOIN product_variants v ON v.id = x.variant_id JOIN products p ON p.id = v.product_id)`
}
