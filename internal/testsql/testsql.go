// Package testsql has the parts of a statement that database tests need to
// write an order by hand: every order has a checkout and a branch (RFC 0027).
package testsql

const (
	// Checkout goes before an INSERT INTO orders, OrderKeys fills its
	// checkout_id and branch_id: a checkout of its own at the head office.
	Checkout = `WITH checkout AS (INSERT INTO checkouts (id, idempotency_key, total, expires_at)
	VALUES (gen_random_uuid(), gen_random_uuid(), 0, now()) RETURNING id) `
	OrderKeys = `(SELECT id FROM checkout), (SELECT id FROM branches WHERE is_hq)`
)

// Payment pays one order: cols and vals are those of the payment besides its
// checkout; the order's id is the first and the last argument.
func Payment(cols, vals string) string {
	return `WITH paid AS (INSERT INTO payments (checkout_id, ` + cols + `)
	VALUES ((SELECT checkout_id FROM orders WHERE id = ?), ` + vals + `) RETURNING id, amount)
INSERT INTO payment_orders (payment_id, order_id, amount) SELECT id, ?, amount FROM paid`
}
