package migration

import "database/sql"

// reportIndexesMigration lets the customer and loyalty reports read only their
// period, and a guest's earlier orders by email (RFC 0014 §6).
func reportIndexesMigration() Migration {
	return Migration{
		Version:     "2026123009",
		Description: "create report indexes",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE INDEX idx_orders_guest_email ON orders (lower(email), paid_at) WHERE customer_id IS NULL;
CREATE INDEX idx_point_entries_created ON point_entries (created_at);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP INDEX IF EXISTS idx_point_entries_created;
DROP INDEX IF EXISTS idx_orders_guest_email;
`)
		},
	}
}
