package report

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

// tableDef is a report that is one query (RFC 0014 §6). The query may use the
// named arguments of args, @group and @tax, and must return every column; its
// other columns are only for sorting. Its markers keep it to a branch (scoped);
// a report without any is only for who reaches every branch.
type tableDef struct {
	columns  []entity.ReportColumn
	query    string
	order    string
	snapshot bool
	// asOf reports show @to only.
	asOf    bool
	grouped bool
	// channeled reports can show one channel's sales only (@channel).
	channeled bool
}

func col(key string, t entity.ReportColumnType) entity.ReportColumn {
	return entity.ReportColumn{Key: key, Type: t}
}

func sum(key string, t entity.ReportColumnType) entity.ReportColumn {
	return entity.ReportColumn{Key: key, Type: t, Total: true}
}

// shopeeSent and shopeeSettled are marketplace orders m of the period.
var shopeeSent, shopeeSettled, _ = marketBetween(since, until)

const (
	// sold: orders o paid in the period and not cancelled.
	sold = ` o.status IN @sales AND o.paid_at >= ` + since + ` AND o.paid_at < ` + until + ` AND {in o.branch_id} `
	// storeSold and storeReturned: store sales s and returns r of the period.
	storeSold     = ` s.status = 'posted' AND s.sold_at >= ` + since + ` AND s.sold_at < ` + until + ` AND {in s.branch_id}`
	storeReturned = ` r.created_at >= ` + since + ` AND r.created_at < ` + until + ` AND {in r.branch_id}`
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
	"sales-summary": {grouped: true, channeled: true, order: "period DESC",
		columns: []entity.ReportColumn{col("period", entity.ColPeriod), sum("orders", entity.ColInt), sum("items", entity.ColQty),
			sum("goods", entity.ColMoney), sum("discount", entity.ColMoney), sum("shipping", entity.ColMoney),
			sum("total", entity.ColMoney), sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT date_trunc(CAST(@group AS text), x.sold_at AT TIME ZONE 'Asia/Jakarta')::date AS period, sum(x.orders) AS orders,
       trim_scale(COALESCE(sum(x.units), 0)) AS items, sum(x.goods) AS goods, sum(x.discount) AS discount,
       sum(x.shipping) AS shipping, sum(x.total) AS total, round(COALESCE(sum(x.cogs), 0)) AS cogs,
       ` + beforeTax + `sum(x.goods - x.discount)` + afterTax + ` - round(COALESCE(sum(x.cogs), 0)) AS gross_profit
FROM ` + costedRows(since, until) + ` x GROUP BY 1`},

	"sales-transactions": {channeled: true, order: "paid_at DESC, order_no",
		columns: []entity.ReportColumn{col("order_no", entity.ColOrder), col("channel", entity.ColChannel), col("paid_at", entity.ColDateTime),
			col("customer", entity.ColText), col("status", entity.ColStatus), sum("goods", entity.ColMoney),
			sum("discount", entity.ColMoney), sum("shipping", entity.ColMoney), sum("total", entity.ColMoney)},
		query: `
SELECT x.number AS order_no, x.channel, x.sold_at AS paid_at, x.customer, x.status, x.goods, x.discount, x.shipping, x.total
FROM ` + salesRows(since, until) + ` x`},

	"sales-by-product": {channeled: true, order: "sales DESC, product, sku",
		columns: []entity.ReportColumn{col("product", entity.ColText), col("sku", entity.ColText), sum("items", entity.ColQty),
			col("orders", entity.ColInt), sum("sales", entity.ColMoney), sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT (array_agg(x.label ORDER BY x.sold_at DESC))[1] AS product, (array_agg(x.sku ORDER BY x.sold_at DESC))[1] AS sku,
       trim_scale(sum(x.qty)) AS items, count(DISTINCT x.sale_id) AS orders, sum(x.sales) AS sales,
       round(COALESCE(sum(x.cogs), 0)) AS cogs,
       ` + beforeTax + `sum(x.sales)` + afterTax + ` - round(COALESCE(sum(x.cogs), 0)) AS gross_profit
FROM ` + itemRows(since, until) + ` x
GROUP BY x.variant_id`},

	"sales-by-category": {channeled: true, order: "sales DESC, category",
		columns: []entity.ReportColumn{col("category", entity.ColText), col("parent", entity.ColText), sum("items", entity.ColQty),
			sum("sales", entity.ColMoney), sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT COALESCE(c.name, '') AS category, COALESCE(up.name, '') AS parent, trim_scale(sum(x.qty)) AS items, sum(x.sales) AS sales,
       round(COALESCE(sum(x.cogs), 0)) AS cogs,
       ` + beforeTax + `sum(x.sales)` + afterTax + ` - round(COALESCE(sum(x.cogs), 0)) AS gross_profit
FROM ` + itemRows(since, until) + ` x
LEFT JOIN products p ON p.id = x.product_id
LEFT JOIN categories c ON c.id = p.category_id
LEFT JOIN categories up ON up.id = c.parent_id
GROUP BY c.id, up.name`},

	"sales-by-hour": {channeled: true, order: "hour",
		columns: []entity.ReportColumn{col("hour", entity.ColText), sum("orders", entity.ColInt), sum("total", entity.ColMoney)},
		query: `
SELECT to_char(x.sold_at AT TIME ZONE 'Asia/Jakarta', 'HH24":00–"HH24":59"') AS hour, sum(x.orders) AS orders, sum(x.total) AS total
FROM ` + salesRows(since, until) + ` x GROUP BY 1`},

	// A store sale's provider is "store" and its method cash, transfer, qris or
	// credit (down payment included); a refund counts under the kind of account it
	// came from, and under credit as far as it took off the debt. A marketplace
	// order counts when it is sent: the buyer paid the marketplace.
	"sales-by-method": {channeled: true, order: "total DESC, provider, method",
		columns: []entity.ReportColumn{col("provider", entity.ColProvider), col("method", entity.ColMethod), sum("payments", entity.ColInt),
			sum("amount", entity.ColMoney), sum("refunds", entity.ColMoney), sum("total", entity.ColMoney)},
		query: `
SELECT x.provider, COALESCE(c.label, max(x.method), '') AS method, sum(x.n) AS payments, sum(x.amount) AS amount,
       sum(x.refund) AS refunds, sum(x.amount - x.refund) AS total
FROM (SELECT p.provider, p.channel_id, p.method, 1 AS n, sum(po.amount) AS amount, 0 AS refund
      FROM payments p JOIN payment_orders po ON po.payment_id = p.id JOIN orders o ON o.id = po.order_id
      WHERE p.status = 'paid' AND p.paid_date ` + dates + ` AND {in o.branch_id}` + online + `GROUP BY p.id
      UNION ALL
      SELECT p.provider, p.channel_id, p.method, 0, 0, r.amount FROM order_refunds r JOIN payments p ON p.id = r.payment_id JOIN orders o ON o.id = r.order_id
      WHERE r.refund_date ` + dates + ` AND {in o.branch_id}` + online + `
      UNION ALL
      SELECT 'store', NULL, s.payment_method, 1, s.total_amount, 0 FROM store_sales s
      WHERE s.status = 'posted' AND s.business_date ` + dates + ` AND {in s.branch_id}` + inStore + `
      UNION ALL
      SELECT 'store', NULL, CASE WHEN a.type = 'cash' THEN 'cash' WHEN s.payment_method IN ('cash', 'credit') THEN 'transfer' ELSE s.payment_method END,
             0, 0, r.total_amount - r.debt_amount
      FROM store_sale_returns r JOIN store_sales s ON s.id = r.store_sale_id JOIN cash_accounts a ON a.id = r.cash_account_id
      WHERE r.business_date ` + dates + ` AND {in r.branch_id}` + inStore + `
      UNION ALL
      SELECT 'store', NULL, 'credit', 0, 0, r.debt_amount FROM store_sale_returns r
      WHERE r.debt_amount > 0 AND r.business_date ` + dates + ` AND {in r.branch_id}` + inStore + `
      UNION ALL
      SELECT 'shopee', NULL, 'shopee', 1, m.total_amount, 0 FROM marketplace_orders m WHERE` + shopeeSent + `
      UNION ALL
      SELECT 'shopee', NULL, 'shopee', 0, 0, m.refund_amount + m.voucher_amount FROM marketplace_orders m WHERE` + shopeeSettled + `) x
LEFT JOIN payment_channels c ON c.id = x.channel_id
GROUP BY x.provider, x.channel_id, c.label, CASE WHEN x.provider = 'store' THEN x.method END`},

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

	// Only orders that were paid: the others never moved money. And voided store sales.
	"sales-cancelled": {channeled: true, order: "cancelled_at DESC, order_no",
		columns: []entity.ReportColumn{col("order_no", entity.ColOrder), col("channel", entity.ColChannel), col("cancelled_at", entity.ColDateTime),
			col("customer", entity.ColText), col("reason", entity.ColText), sum("total", entity.ColMoney),
			sum("refunded", entity.ColMoney)},
		query: `
SELECT o.order_no, 'online' AS channel, o.cancelled_at, o.contact_name AS customer, COALESCE(o.cancel_reason, '') AS reason, o.total,
       COALESCE((SELECT sum(amount) FROM order_refunds WHERE order_id = o.id), 0) AS refunded
FROM orders o
WHERE o.paid_at IS NOT NULL AND o.cancelled_at IS NOT NULL AND o.cancelled_at >= ` + since + ` AND o.cancelled_at < ` + until + ` AND {in o.branch_id}` + online + `
UNION ALL
SELECT s.number, 'store', s.voided_at, s.buyer_name, s.void_reason, s.total_amount, s.total_amount
FROM store_sales s
WHERE s.status = 'voided' AND s.voided_at >= ` + since + ` AND s.voided_at < ` + until + ` AND {in s.branch_id}` + inStore + `
UNION ALL
SELECT m.number, 'shopee', m.cancelled_at, m.buyer, m.cancel_reason, m.total_amount, m.total_amount
FROM marketplace_orders m
WHERE m.status = 'cancelled' AND m.paid_at IS NOT NULL AND m.cancelled_at >= ` + since + ` AND m.cancelled_at < ` + until + ` AND {in m.branch_id}` + onShopee},

	// Orders that never became a sale, by the day they were placed.
	"sales-unpaid": {order: "created_at DESC, order_no",
		columns: []entity.ReportColumn{col("order_no", entity.ColOrder), col("created_at", entity.ColDateTime),
			col("customer", entity.ColText), col("phone", entity.ColText), col("method", entity.ColText),
			col("status", entity.ColStatus), col("reason", entity.ColText), sum("total", entity.ColMoney)},
		query: `
SELECT o.order_no, o.created_at, o.contact_name AS customer, o.phone, COALESCE(m.method, '') AS method, o.status,
       COALESCE(o.cancel_reason, '') AS reason, o.total
FROM orders o
LEFT JOIN LATERAL (SELECT COALESCE(c.label, p.method) AS method FROM payments p JOIN payment_orders po ON po.payment_id = p.id AND po.order_id = o.id
                   LEFT JOIN payment_channels c ON c.provider = p.provider AND c.method = p.method ORDER BY p.created_at DESC LIMIT 1) m ON true
WHERE o.paid_at IS NULL AND o.status IN ('EXPIRED', 'CANCELLED') AND o.created_at >= ` + since + ` AND o.created_at < ` + until + ` AND {in o.branch_id}`},

	// Averages over the orders that got that far. Collected orders have no courier.
	// A parcel's steps belong to its tracking number, as on the order page.
	"delivery-speed": {order: "orders DESC, courier, service",
		columns: []entity.ReportColumn{col("courier", entity.ColText), col("service", entity.ColText), sum("orders", entity.ColInt),
			sum("arrived", entity.ColInt), col("to_pack", entity.ColDuration), col("to_ship", entity.ColDuration),
			col("in_transit", entity.ColDuration), col("to_door", entity.ColDuration), sum("failed", entity.ColInt)},
		query: `
SELECT o.courier_name AS courier, o.service_name AS service, count(*) AS orders, count(o.delivered_at) AS arrived,
       round(avg(extract(epoch FROM o.processing_at - CASE WHEN o.paid_at > o.processing_at THEN o.created_at ELSE o.paid_at END)) / 60) AS to_pack,
       round(avg(extract(epoch FROM o.shipped_at - o.processing_at)) / 60) AS to_ship,
       round(avg(extract(epoch FROM o.delivered_at - o.shipped_at)) / 60) AS in_transit,
       round(avg(extract(epoch FROM o.delivered_at - CASE WHEN o.paid_at > o.processing_at THEN o.created_at ELSE o.paid_at END)) / 60) AS to_door,
       count(*) FILTER (WHERE EXISTS (
           SELECT 1 FROM shipment_events e LEFT JOIN shipments s ON s.order_id = e.order_id
           WHERE e.order_id = o.id AND e.status = 'delivery_failed' AND (e.source = 'admin' OR e.tracking_no = s.tracking_no))) AS failed
FROM orders o WHERE` + sold + `AND o.courier_code <> '` + entity.CourierPickup + `'
GROUP BY 1, 2`},

	// Sessions that started in the period, also those that sold nothing.
	"flash-sessions": {order: "starts_at DESC, flash_sale",
		columns: []entity.ReportColumn{col("flash_sale", entity.ColText), col("starts_at", entity.ColDateTime), col("ends_at", entity.ColDateTime),
			col("products", entity.ColInt), sum("quota", entity.ColInt), sum("items", entity.ColInt), col("sold_share", entity.ColPercent),
			sum("orders", entity.ColInt), sum("sales", entity.ColMoney), sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT f.title AS flash_sale, f.starts_at, f.ends_at, s.products, s.quota, x.items, round(100.0 * x.items / NULLIF(s.quota, 0), 1) AS sold_share,
       x.orders, x.sales, round(x.cogs) AS cogs, ` + beforeTax + `x.sales` + afterTax + ` - round(x.cogs) AS gross_profit
FROM flash_sales f
JOIN LATERAL (SELECT count(*) AS products, COALESCE(sum(quota), 0) AS quota FROM flash_sale_items WHERE flash_sale_id = f.id) s ON true
JOIN LATERAL (SELECT count(DISTINCT o.id) AS orders, COALESCE(sum(i.quantity), 0) AS items, COALESCE(sum(i.line_total), 0) AS sales,
                     COALESCE(sum(i.cogs_amount), 0) AS cogs
              FROM flash_sale_items fi JOIN order_items i ON i.flash_sale_item_id = fi.id
              JOIN orders o ON o.id = i.order_id AND o.status IN @sales AND {in o.branch_id}
              WHERE fi.flash_sale_id = f.id) x ON true
WHERE f.starts_at >= ` + since + ` AND f.starts_at < ` + until},

	"sales-by-branch": {channeled: true, order: "total DESC, branch",
		columns: []entity.ReportColumn{col("branch", entity.ColText), sum("orders", entity.ColInt), sum("items", entity.ColQty), sum("goods", entity.ColMoney),
			sum("discount", entity.ColMoney), sum("shipping", entity.ColMoney), sum("total", entity.ColMoney),
			sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT b.name AS branch, sum(x.orders) AS orders, trim_scale(COALESCE(sum(x.units), 0)) AS items, sum(x.goods) AS goods,
       sum(x.discount) AS discount, sum(x.shipping) AS shipping, sum(x.total) AS total, round(COALESCE(sum(x.cogs), 0)) AS cogs,
       ` + beforeTax + `sum(x.goods - x.discount)` + afterTax + ` - round(COALESCE(sum(x.cogs), 0)) AS gross_profit
FROM ` + costedRows(since, until) + ` x JOIN branches b ON b.id = x.branch_id GROUP BY b.id`},

	// Store sales by who posted them; a return counts for who took it back.
	"sales-by-seller": {order: "net DESC, seller",
		columns: []entity.ReportColumn{col("seller", entity.ColText), sum("entries", entity.ColInt), sum("gross_sales", entity.ColMoney),
			sum("returned_amount", entity.ColMoney), sum("net", entity.ColMoney), col("average", entity.ColMoney),
			sum("cogs", entity.ColMoney), sum("gross_profit", entity.ColMoney)},
		query: `
SELECT COALESCE(a.name, '') AS seller, sum(x.n) AS entries, sum(x.sold) AS gross_sales, sum(x.back) AS returned_amount, sum(x.sold - x.back) AS net,
       round(sum(x.sold) / NULLIF(sum(x.n), 0)) AS average, round(sum(x.cogs)) AS cogs,
       ` + beforeTax + `sum(x.sold - x.back)` + afterTax + ` - round(sum(x.cogs)) AS gross_profit
FROM (SELECT s.posted_by AS admin_id, 1 AS n, s.total_amount AS sold, 0 AS back, s.cogs_amount AS cogs
      FROM store_sales s WHERE` + storeSold + `
      UNION ALL
      SELECT r.created_by, 0, 0, r.total_amount, -r.cogs_amount FROM store_sale_returns r WHERE` + storeReturned + `) x
LEFT JOIN admins a ON a.id = x.admin_id GROUP BY a.id`},

	// Store sales by customer; those without one are one row without a name.
	// What is owed is as of now, whatever the period.
	"sales-by-buyer": {order: "net DESC, buyer",
		columns: []entity.ReportColumn{col("buyer", entity.ColText), col("phone", entity.ColText), sum("entries", entity.ColInt),
			sum("gross_sales", entity.ColMoney), sum("returned_amount", entity.ColMoney), sum("net", entity.ColMoney),
			sum("on_credit", entity.ColMoney), sum("owed", entity.ColMoney), col("last_sale", entity.ColDateTime)},
		query: `
SELECT COALESCE(b.name, '') AS buyer, COALESCE(b.phone, '') AS phone, sum(x.n) AS entries, sum(x.sold) AS gross_sales, sum(x.back) AS returned_amount,
       sum(x.sold - x.back) AS net, sum(x.credit) AS on_credit, max(x.sold_at) AS last_sale,
       COALESCE((SELECT sum(o.owed_amount) FROM store_sales o WHERE o.customer_id = b.id AND o.owed_amount > 0 AND {in o.branch_id}), 0) AS owed
FROM (SELECT s.customer_id, 1 AS n, s.total_amount AS sold, 0 AS back, CASE WHEN s.payment_method = 'credit' THEN s.total_amount ELSE 0 END AS credit, s.sold_at
      FROM store_sales s WHERE` + storeSold + `
      UNION ALL
      SELECT s.customer_id, 0, 0, r.total_amount, 0, NULL
      FROM store_sale_returns r JOIN store_sales s ON s.id = r.store_sale_id WHERE` + storeReturned + `) x
LEFT JOIN customers b ON b.id = x.customer_id GROUP BY b.id`},

	// What staff took off store sales by hand; online discounts are promotions.
	"sales-discounts": {order: "date DESC, number DESC",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("number", entity.ColText), col("buyer", entity.ColText), col("seller", entity.ColText),
			sum("list_amount", entity.ColMoney), sum("line_discount", entity.ColMoney), sum("sale_discount", entity.ColMoney),
			sum("discount", entity.ColMoney), col("discount_share", entity.ColPercent)},
		query: `
SELECT s.business_date AS date, s.number, s.buyer_name AS buyer, COALESCE(a.name, '') AS seller, l.list AS list_amount, l.list - s.goods_amount AS line_discount,
       s.discount_amount AS sale_discount, l.list - s.total_amount AS discount, round(100 * (l.list - s.total_amount) / NULLIF(l.list, 0), 1) AS discount_share
FROM store_sales s
JOIN LATERAL (SELECT sum(round(qty * unit_price, 2)) AS list FROM store_sale_lines WHERE store_sale_id = s.id) l ON true
LEFT JOIN admins a ON a.id = s.posted_by
WHERE` + storeSold + ` AND l.list > s.total_amount`},

	// Store returns; written_off is the cost of what did not go back on the shelf.
	"sales-returns": {order: "date DESC, number DESC",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("number", entity.ColText), col("sale_no", entity.ColText), col("buyer", entity.ColText),
			col("reason", entity.ColText), sum("qty", entity.ColQty), sum("total", entity.ColMoney), sum("debt_cut", entity.ColMoney),
			sum("paid_back", entity.ColMoney), sum("written_off", entity.ColMoney)},
		query: `
SELECT r.business_date AS date, r.number, s.number AS sale_no, s.buyer_name AS buyer, r.reason,
       trim_scale((SELECT sum(x.qty * l.factor) FROM store_sale_return_lines x JOIN store_sale_lines l ON l.id = x.store_sale_line_id
                   WHERE x.store_sale_return_id = r.id)) AS qty,
       r.total_amount AS total, r.debt_amount AS debt_cut, r.total_amount - r.debt_amount AS paid_back, round(r.written_off_amount) AS written_off
FROM store_sale_returns r JOIN store_sales s ON s.id = r.store_sale_id
WHERE` + storeReturned},

	// The store's own couriers, by trips started in the period.
	"deliveries-by-driver": {order: "delivered DESC, driver",
		columns: []entity.ReportColumn{col("driver", entity.ColText), sum("trips", entity.ColInt), sum("stops", entity.ColInt), sum("delivered", entity.ColInt),
			sum("failed", entity.ColInt), col("success_share", entity.ColPercent), col("per_trip", entity.ColDuration)},
		query: `
SELECT a.name AS driver, count(*) AS trips, sum(s.stops) AS stops, sum(s.delivered) AS delivered, sum(s.failed) AS failed,
       round(100.0 * sum(s.delivered) / NULLIF(sum(s.delivered + s.failed), 0), 1) AS success_share,
       round(avg(extract(epoch FROM t.finished_at - t.started_at)) / 60) AS per_trip
FROM delivery_trips t JOIN admins a ON a.id = t.driver_id
JOIN LATERAL (SELECT count(*) AS stops, count(*) FILTER (WHERE status = 'delivered') AS delivered, count(*) FILTER (WHERE status = 'failed') AS failed
              FROM delivery_stops WHERE trip_id = t.id) s ON true
WHERE t.status <> 'cancelled' AND {in t.branch_id} AND t.started_at >= ` + since + ` AND t.started_at < ` + until + `
GROUP BY a.id`},

	// --- Customers ---
	// A guest order counts for the customer with the same email.
	"top-customers": {order: "total DESC, customer",
		columns: []entity.ReportColumn{col("customer", entity.ColText), col("email", entity.ColText), sum("orders", entity.ColInt),
			sum("online", entity.ColMoney), sum("store", entity.ColMoney), sum("total", entity.ColMoney), col("last_order", entity.ColDateTime)},
		query: `
SELECT (array_agg(x.name ORDER BY x.at DESC))[1] AS customer, (array_agg(x.email ORDER BY x.email = '', x.at DESC))[1] AS email,
       count(*) AS orders, sum(x.online) AS online, sum(x.store) AS store, sum(x.online + x.store) AS total, max(x.at) AS last_order
FROM (SELECT COALESCE(o.customer_id::text, m.id::text, lower(o.email)) AS who, o.contact_name AS name, o.email, o.total AS online, 0 AS store,
             o.paid_at AS at
      FROM orders o LEFT JOIN customers m ON o.customer_id IS NULL AND m.email = lower(o.email)
      WHERE` + sold + `
      UNION ALL
      SELECT s.customer_id::text, s.buyer_name, COALESCE(c.email, ''), 0, s.total_amount - s.returned_amount, s.sold_at
      FROM store_sales s JOIN customers c ON c.id = s.customer_id WHERE` + storeSold + `) x
GROUP BY x.who`},

	// Online only. New: the first order ever is in this row.
	"customers-retention": {grouped: true, order: "period DESC",
		columns: []entity.ReportColumn{col("period", entity.ColPeriod), col("buyers", entity.ColInt), sum("new_buyers", entity.ColInt),
			col("returning_buyers", entity.ColInt), col("returning_share", entity.ColPercent), sum("orders", entity.ColInt),
			sum("new_sales", entity.ColMoney), sum("returning_sales", entity.ColMoney), sum("total", entity.ColMoney)},
		query: `
SELECT period, count(*) AS buyers, count(*) FILTER (WHERE is_new) AS new_buyers, count(*) FILTER (WHERE NOT is_new) AS returning_buyers,
       round(100.0 * count(*) FILTER (WHERE NOT is_new) / count(*), 1) AS returning_share, sum(orders) AS orders,
       COALESCE(sum(total) FILTER (WHERE is_new), 0) AS new_sales, COALESCE(sum(total) FILTER (WHERE NOT is_new), 0) AS returning_sales,
       sum(total) AS total
FROM (
    SELECT b.period, b.orders, b.total,
           b.period = min(b.period) OVER (PARTITION BY b.customer_id, b.email)
           AND NOT EXISTS (SELECT 1 FROM orders p WHERE p.customer_id = b.customer_id AND p.status IN @sales AND p.paid_at < ` + since + ` AND {in p.branch_id})
           AND NOT EXISTS (SELECT 1 FROM orders p WHERE p.customer_id IS NULL AND lower(p.email) = b.email
                           AND p.status IN @sales AND p.paid_at < ` + since + ` AND {in p.branch_id}) AS is_new
    FROM (SELECT date_trunc(CAST(@group AS text), o.paid_at AT TIME ZONE 'Asia/Jakarta')::date AS period, c.id AS customer_id,
                 COALESCE(c.email, lower(o.email)) AS email, count(*) AS orders, sum(o.total) AS total
          FROM orders o LEFT JOIN customers c ON c.id = o.customer_id OR (o.customer_id IS NULL AND c.email = lower(o.email))
          WHERE` + sold + `GROUP BY 1, 2, 3) b) x
GROUP BY period`},

	// Only who earned points this year: everyone else is in the lowest tier.
	"loyalty-tiers": {snapshot: true, order: "min_points DESC",
		columns: []entity.ReportColumn{col("tier", entity.ColText), col("min_points", entity.ColInt), sum("customers", entity.ColInt),
			col("share", entity.ColPercent), sum("points", entity.ColInt), col("average_points", entity.ColInt)},
		query: `
SELECT t.name AS tier, t.min_points, count(p.customer_id) AS customers,
       round(100.0 * count(p.customer_id) / NULLIF(sum(count(p.customer_id)) OVER (), 0), 1) AS share,
       COALESCE(sum(p.points), 0) AS points, round(COALESCE(avg(p.points), 0)) AS average_points
FROM (SELECT name, min_points, lead(min_points) OVER (ORDER BY min_points) AS up_to
      FROM jsonb_to_recordset(CAST(@tiers AS jsonb)) AS j(name text, min_points int)) t
LEFT JOIN customer_points p ON p.year = @year AND p.points > 0 AND p.points >= t.min_points AND (t.up_to IS NULL OR p.points < t.up_to)
GROUP BY t.name, t.min_points`},

	"loyalty-points": {grouped: true, order: "period DESC",
		columns: []entity.ReportColumn{col("period", entity.ColPeriod), sum("orders", entity.ColInt), col("customers", entity.ColInt),
			sum("points", entity.ColInt)},
		query: `
SELECT date_trunc(CAST(@group AS text), created_at AT TIME ZONE 'Asia/Jakarta')::date AS period,
       count(DISTINCT COALESCE(order_id, store_sale_id)) AS orders, count(DISTINCT customer_id) AS customers, sum(points) AS points
FROM point_entries WHERE created_at >= ` + since + ` AND created_at < ` + until + `
GROUP BY 1`},

	// The worst first. Hidden reviews count too: the shop should see them.
	"reviews-by-product": {order: "rating, reviews DESC, product",
		columns: []entity.ReportColumn{col("product", entity.ColText), sum("reviews", entity.ColInt), col("rating", entity.ColRating),
			sum("low", entity.ColInt), sum("unanswered", entity.ColInt), sum("hidden", entity.ColInt)},
		query: `
SELECT p.name AS product, count(*) AS reviews, round(avg(r.rating), 1) AS rating, count(*) FILTER (WHERE r.rating <= 2) AS low,
       count(*) FILTER (WHERE r.reply = '') AS unanswered, count(*) FILTER (WHERE r.is_hidden) AS hidden
FROM product_reviews r JOIN products p ON p.id = r.product_id
WHERE r.created_at >= ` + since + ` AND r.created_at < ` + until + `
GROUP BY p.id`},

	// --- Finance ---
	// One row for each order a payment pays.
	"payments": {order: "paid_at DESC, order_no",
		columns: []entity.ReportColumn{col("paid_at", entity.ColDateTime), col("order_no", entity.ColOrder), col("provider", entity.ColProvider),
			col("method", entity.ColText), col("reference", entity.ColText), col("payout", entity.ColPayout),
			col("payout_no", entity.ColText), sum("amount", entity.ColMoney)},
		query: `
SELECT p.paid_at, o.order_no, p.provider, COALESCE(c.label, p.method, '') AS method, COALESCE(p.provider_ref, '') AS reference,
       CASE WHEN NOT p.requires_clearing THEN 'direct' WHEN s.id IS NULL THEN 'waiting' ELSE 'paid_out' END AS payout,
       COALESCE(s.number, '') AS payout_no, po.amount
FROM payments p JOIN payment_orders po ON po.payment_id = p.id JOIN orders o ON o.id = po.order_id
LEFT JOIN payment_channels c ON c.id = p.channel_id
LEFT JOIN clearing_settlements s ON s.id = p.clearing_settlement_id
WHERE p.status = 'paid' AND {in o.branch_id} AND p.paid_date ` + dates},

	"cash-book": {order: "date DESC, occurred_at DESC, id",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("account", entity.ColText), col("kind", entity.ColCashKind),
			col("number", entity.ColText), col("notes", entity.ColText), sum("cash_in", entity.ColMoney), sum("cash_out", entity.ColMoney)},
		query: `
SELECT e.business_date AS date, e.occurred_at, e.id, a.name AS account, e.entry_type AS kind, COALESCE(e.reference_number, '') AS number,
       COALESCE(e.notes, '') AS notes, greatest(e.amount, 0) AS cash_in, greatest(-e.amount, 0) AS cash_out
FROM cash_account_entries e JOIN cash_accounts a ON a.id = e.cash_account_id
WHERE {in a.branch_id} AND e.business_date ` + dates},

	// Moving money between own accounts is not cash in or out.
	"cash-flow": {order: "net DESC, kind",
		columns: []entity.ReportColumn{col("kind", entity.ColCashKind), sum("cash_in", entity.ColMoney),
			sum("cash_out", entity.ColMoney), sum("net", entity.ColMoney)},
		query: `
SELECT e.entry_type AS kind, COALESCE(sum(e.amount) FILTER (WHERE e.amount > 0), 0) AS cash_in,
       COALESCE(-sum(e.amount) FILTER (WHERE e.amount < 0), 0) AS cash_out, sum(e.amount) AS net
FROM cash_account_entries e JOIN cash_accounts a ON a.id = e.cash_account_id
WHERE {in a.branch_id} AND e.entry_type NOT IN ('transfer_in', 'transfer_out') AND e.business_date ` + dates + `
GROUP BY e.entry_type`},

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
FROM (SELECT date_trunc('month', s.sold_at AT TIME ZONE 'Asia/Jakarta')::date AS month, sum(s.goods - s.discount) AS sales,
             sum(s.goods - s.discount) - ` + beforeTax + `sum(s.goods - s.discount)` + afterTax + ` AS output_tax, 0 AS base, 0 AS input_tax
      FROM ` + salesRows(since, until) + ` s GROUP BY 1
      UNION ALL
      SELECT date_trunc('month', business_date)::date, 0, 0, sum(total_amount - tax_amount), sum(tax_amount)
      FROM purchases WHERE status = 'posted' AND tax_enabled AND tax_amount > 0 AND {in branch_id} AND business_date ` + dates + ` GROUP BY 1) x
GROUP BY month`},

	// Money sent back for online orders, from an own account or through the gateway.
	"refunds": {order: "date DESC, order_no",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("order_no", entity.ColOrder), col("customer", entity.ColText), col("reason", entity.ColText),
			col("account", entity.ColText), sum("amount", entity.ColMoney)},
		query: `
SELECT r.refund_date AS date, o.order_no, o.contact_name AS customer, COALESCE(NULLIF(o.cancel_reason, ''), r.note, '') AS reason,
       COALESCE(a.name, c.label, '') AS account, r.amount
FROM order_refunds r JOIN orders o ON o.id = r.order_id
LEFT JOIN cash_accounts a ON a.id = r.cash_account_id
LEFT JOIN payment_channels c ON c.id = r.channel_id
WHERE {in o.branch_id} AND r.refund_date ` + dates},

	// Down payments are not here: they are part of the sale.
	"receivable-payments": {order: "date DESC, number DESC",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("number", entity.ColText), col("buyer", entity.ColText), col("sales_paid", entity.ColText),
			col("method", entity.ColMethod), col("account", entity.ColText), col("seller", entity.ColText),
			sum("amount", entity.ColMoney)},
		query: `
SELECT p.business_date AS date, p.number, b.name AS buyer, p.method, a.name AS account, COALESCE(u.name, '') AS seller, p.amount,
       COALESCE((SELECT string_agg(s.number, ', ' ORDER BY s.number) FROM receivable_allocations x JOIN store_sales s ON s.id = x.store_sale_id
                 WHERE x.receivable_payment_id = p.id), '') AS sales_paid
FROM receivable_payments p JOIN customers b ON b.id = p.customer_id JOIN cash_accounts a ON a.id = p.cash_account_id
LEFT JOIN admins u ON u.id = p.created_by
WHERE p.status = 'posted' AND {in p.branch_id} AND p.business_date ` + dates},

	// --- Stock ---
	"stock-low": {snapshot: true, order: "available, product, sku",
		columns: []entity.ReportColumn{col("product", entity.ColText), col("sku", entity.ColText), col("on_hand", entity.ColQty),
			col("reserved", entity.ColQty), col("available", entity.ColQty), col("minimum", entity.ColQty), col("unit", entity.ColText)},
		query: `
SELECT * FROM (
    SELECT ` + variantName + ` AS product, v.sku, COALESCE(t.on_hand, 0) AS on_hand, COALESCE(t.reserved, 0) AS reserved,
           COALESCE(t.on_hand - t.reserved, 0) AS available, COALESCE(p.min_stock_qty, stock_low_threshold()) AS minimum, u.code AS unit
    FROM product_variants v JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
    LEFT JOIN {totals} t ON t.variant_id = v.id
    WHERE v.is_active AND p.status = 'active') x
WHERE available <= minimum`},

	// Today's stock less what moved after the day, like stock-movements.
	"stock-as-of": {asOf: true, order: "value DESC, product, sku",
		columns: []entity.ReportColumn{col("product", entity.ColText), col("sku", entity.ColText), col("on_hand", entity.ColQty),
			col("unit", entity.ColText), col("average_cost", entity.ColMoney), sum("value", entity.ColMoney)},
		query: `
SELECT product, sku, on_hand, unit, CASE WHEN on_hand > 0 THEN round(value / on_hand) ELSE 0 END AS average_cost, round(value) AS value
FROM (SELECT ` + variantName + ` AS product, v.sku, t.on_hand - COALESCE(x.qty, 0) AS on_hand, u.code AS unit, t.value - COALESCE(x.cost, 0) AS value
      FROM {totals} t
      JOIN product_variants v ON v.id = t.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
      LEFT JOIN (SELECT variant_id, sum(qty_base) AS qty, sum(total_cost) AS cost FROM stock_movements
                 WHERE business_date > CAST(@to AS date) AND {at warehouse_id} GROUP BY variant_id) x ON x.variant_id = t.variant_id) y
WHERE on_hand <> 0 OR round(value) <> 0`},

	// Moves between warehouses do not change the total, moves between branches do
	// for one of them. The closing stock is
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
      WHERE business_date >= CAST(@from AS date) AND {at warehouse_id} AND {outside}
      GROUP BY variant_id
      HAVING bool_or(business_date <= CAST(@to AS date))) x
JOIN product_variants v ON v.id = x.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
LEFT JOIN {totals} t ON t.variant_id = v.id`},

	"stock-slow": {order: "value DESC, on_hand DESC, product, sku",
		columns: []entity.ReportColumn{col("product", entity.ColText), col("sku", entity.ColText), col("last_sold", entity.ColDateTime),
			col("on_hand", entity.ColQty), col("unit", entity.ColText), sum("value", entity.ColMoney)},
		query: `
SELECT ` + variantName + ` AS product, v.sku, t.on_hand, u.code AS unit, round(t.value) AS value,
       greatest((SELECT max(o.paid_at) FROM order_items i JOIN orders o ON o.id = i.order_id
                 WHERE i.variant_id = v.id AND o.status IN @sales AND {in o.branch_id}),
                (SELECT max(s.sold_at) FROM store_sale_lines l JOIN store_sales s ON s.id = l.store_sale_id
                 WHERE l.variant_id = v.id AND s.status = 'posted' AND {in s.branch_id}),
                (SELECT max(m.booked_at) FROM marketplace_order_lines l JOIN marketplace_orders m ON m.id = l.order_id
                 WHERE l.variant_id = v.id AND {in m.branch_id})) AS last_sold
FROM {totals} t
JOIN product_variants v ON v.id = t.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
WHERE t.on_hand > 0
  AND v.id NOT IN (SELECT i.variant_id FROM orders o JOIN order_items i ON i.order_id = o.id WHERE i.variant_id IS NOT NULL AND` + sold + `
                   UNION ALL
                   SELECT l.variant_id FROM store_sales s JOIN store_sale_lines l ON l.store_sale_id = s.id
                   WHERE s.status = 'posted' AND s.sold_at >= ` + since + ` AND s.sold_at < ` + until + ` AND {in s.branch_id}
                   UNION ALL
                   SELECT l.variant_id FROM marketplace_orders m JOIN marketplace_order_lines l ON l.order_id = m.id
                   WHERE m.booked_at >= ` + since + ` AND m.booked_at < ` + until + ` AND {in m.branch_id})`},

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
WHERE {in w.branch_id} AND sb.expiry_date <= CAST(@today AS date) + 90`},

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
WHERE d.status = 'posted' AND {in d.branch_id} AND d.business_date ` + dates},

	// Its quantity and value are what moved, so a corrected line shows its result.
	"stock-adjustments": {order: "date DESC, number DESC, product, sku",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("number", entity.ColText), col("warehouse", entity.ColText), col("product", entity.ColText),
			col("sku", entity.ColText), col("reason", entity.ColReason), col("qty", entity.ColQty), col("unit", entity.ColText),
			sum("value", entity.ColMoney), col("notes", entity.ColText)},
		query: `
SELECT d.business_date AS date, d.number, w.name AS warehouse, ` + variantName + ` AS product, v.sku, l.reason, m.qty, u.code AS unit, round(m.cost) AS value,
       COALESCE(NULLIF(l.notes, ''), d.notes) AS notes
FROM stock_adjustments d JOIN stock_adjustment_lines l ON l.stock_adjustment_id = d.id
JOIN LATERAL (SELECT sum(qty_base) AS qty, sum(total_cost) AS cost FROM stock_movements
              WHERE reference_type = 'stock_adjustment' AND reference_id = d.id AND reference_line_id = l.id) m ON true
JOIN warehouses w ON w.id = d.warehouse_id
JOIN product_variants v ON v.id = l.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
WHERE d.status = 'posted' AND m.qty <> 0 AND {in d.branch_id} AND d.business_date ` + dates},

	// Each side of a transfer between branches sees it.
	"stock-transfers": {order: "date DESC, number DESC, product, sku",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("number", entity.ColText), col("from_warehouse", entity.ColText),
			col("to_warehouse", entity.ColText), col("product", entity.ColText), col("sku", entity.ColText), col("qty", entity.ColQty),
			col("unit", entity.ColText), sum("value", entity.ColMoney)},
		query: `
SELECT d.business_date AS date, d.number, f.name AS from_warehouse, t.name AS to_warehouse, ` + variantName + ` AS product, v.sku, m.qty, u.code AS unit,
       round(m.cost) AS value
FROM stock_transfers d JOIN stock_transfer_lines l ON l.stock_transfer_id = d.id
JOIN LATERAL (SELECT -sum(qty_base) AS qty, -sum(total_cost) AS cost FROM stock_movements
              WHERE reference_type = 'stock_transfer' AND reference_id = d.id AND reference_line_id = l.id AND warehouse_id = d.source_warehouse_id) m ON true
JOIN warehouses f ON f.id = d.source_warehouse_id JOIN warehouses t ON t.id = d.dest_warehouse_id
JOIN product_variants v ON v.id = l.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id
WHERE d.status = 'posted' AND m.qty <> 0 AND ({in d.source_branch_id} OR {in d.dest_branch_id}) AND d.business_date ` + dates},

	// What customers owe the stores today, by how long it is overdue.
	"receivable-aging": {snapshot: true, order: "total DESC, buyer",
		columns: []entity.ReportColumn{col("buyer", entity.ColText), col("phone", entity.ColText), sum("sales", entity.ColInt),
			sum("not_due", entity.ColMoney), sum("to30", entity.ColMoney), sum("to60", entity.ColMoney), sum("to90", entity.ColMoney),
			sum("over90", entity.ColMoney), sum("total", entity.ColMoney)},
		query: `
SELECT b.name AS buyer, COALESCE(b.phone, '') AS phone, count(*) AS sales,
       COALESCE(sum(x.owed) FILTER (WHERE x.late <= 0), 0) AS not_due, COALESCE(sum(x.owed) FILTER (WHERE x.late BETWEEN 1 AND 30), 0) AS to30,
       COALESCE(sum(x.owed) FILTER (WHERE x.late BETWEEN 31 AND 60), 0) AS to60, COALESCE(sum(x.owed) FILTER (WHERE x.late BETWEEN 61 AND 90), 0) AS to90,
       COALESCE(sum(x.owed) FILTER (WHERE x.late > 90), 0) AS over90, sum(x.owed) AS total
FROM (SELECT customer_id, owed_amount AS owed, CAST(@today AS date) - due_date AS late FROM store_sales
      WHERE owed_amount > 0 AND {in branch_id}) x JOIN customers b ON b.id = x.customer_id
GROUP BY b.id`},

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
            WHERE d.status = 'posted' AND {in d.branch_id} AND d.business_date ` + dates + `
            UNION ALL
            SELECT l.variant_id, 0, l.qty * l.factor, 0, 0
            FROM purchase_returns d JOIN purchase_return_lines l ON l.purchase_return_id = d.id
            WHERE d.status = 'posted' AND {in d.branch_id} AND d.business_date ` + dates + `) y
      GROUP BY variant_id) x
JOIN product_variants v ON v.id = x.variant_id JOIN products p ON p.id = v.product_id JOIN units_of_measure u ON u.id = v.uom_id`},

	// Paid and remaining are as of now.
	"purchases-transactions": {order: "date DESC, number DESC",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("number", entity.ColText), col("supplier", entity.ColText),
			col("invoice_no", entity.ColText), col("payment", entity.ColMethod), col("due_date", entity.ColDate),
			sum("tax", entity.ColMoney), sum("total", entity.ColMoney), sum("paid", entity.ColMoney), sum("remaining", entity.ColMoney)},
		query: `
SELECT d.business_date AS date, d.number, COALESCE(s.name, '') AS supplier, d.supplier_invoice_no AS invoice_no, d.payment_type AS payment, d.due_date,
       d.tax_amount AS tax, d.total_amount AS total, d.paid_amount AS paid, d.total_amount - d.paid_amount AS remaining
FROM purchases d LEFT JOIN suppliers s ON s.id = d.supplier_id
WHERE d.status = 'posted' AND {in d.branch_id} AND d.business_date ` + dates},

	"purchases-returns": {order: "date DESC, number DESC",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("number", entity.ColText), col("supplier", entity.ColText),
			col("purchase_no", entity.ColText), col("settlement", entity.ColSettlement), col("notes", entity.ColText),
			sum("total", entity.ColMoney), sum("cogs", entity.ColMoney), sum("difference", entity.ColMoney)},
		query: `
SELECT d.business_date AS date, d.number, COALESCE(s.name, '') AS supplier, COALESCE(b.number, '') AS purchase_no, d.settlement, d.notes,
       d.total_amount AS total, round(d.cogs_amount) AS cogs, d.total_amount - round(d.cogs_amount) AS difference
FROM purchase_returns d LEFT JOIN suppliers s ON s.id = d.supplier_id LEFT JOIN purchases b ON b.id = d.purchase_id
WHERE d.status = 'posted' AND {in d.branch_id} AND d.business_date ` + dates},

	// Debt cut by a return is a payment too, without an account.
	"purchases-payments": {order: "date DESC, number DESC",
		columns: []entity.ReportColumn{col("date", entity.ColDate), col("number", entity.ColText), col("supplier", entity.ColText),
			col("purchases_paid", entity.ColText), col("method", entity.ColMethod), col("account", entity.ColText),
			sum("amount", entity.ColMoney)},
		query: `
SELECT p.business_date AS date, p.number, s.name AS supplier, p.method, COALESCE(a.name, '') AS account, p.amount,
       COALESCE((SELECT string_agg(d.number, ', ' ORDER BY d.number) FROM supplier_payment_allocations x JOIN purchases d ON d.id = x.purchase_id
                 WHERE x.supplier_payment_id = p.id), '') AS purchases_paid
FROM supplier_payments p JOIN suppliers s ON s.id = p.supplier_id LEFT JOIN cash_accounts a ON a.id = p.cash_account_id
WHERE p.status = 'posted' AND {in p.branch_id} AND p.business_date ` + dates},
}

// Table runs a table report; nil when there is no report with this code.
func (r *Repository) Table(ctx context.Context, code string, q entity.TableQuery) (*entity.TableReport, error) {
	def, ok := tables[code]
	if !ok {
		return nil, nil
	}
	branched := marker.MatchString(def.query)
	if !branched && !branch.Company(ctx) {
		// What no branch has a part of belongs to the company.
		return nil, repository.ErrCompanyOnly
	}
	in := args(q.Period)
	in["group"], in["tax"], in["today"] = q.Group, q.TaxRate, q.Today.Format(dateLayout)
	in["tiers"], in["year"] = q.Tiers, q.Today.Year()
	if def.channeled {
		in["channel"] = string(q.Channel)
	}
	page, limit := q.Page, entity.ReportPageSize
	if q.All {
		page, limit = 1, entity.ReportExportLimit
	}
	in["limit"], in["offset"] = limit+1, (page-1)*limit

	out := &entity.TableReport{Code: code, Period: q.Period, Snapshot: def.snapshot, AsOf: def.asOf, Branched: branched, Grouped: def.grouped, Group: q.Group,
		Channeled: def.channeled, Columns: def.columns, Page: page, Limit: limit, Totals: map[string]string{}, Rows: []map[string]string{}}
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
	with := "WITH q AS (" + scoped(ctx, def.query) + "\n) SELECT "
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
	if len(out.Rows) > limit {
		out.Rows, out.HasMore = out.Rows[:limit], true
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
