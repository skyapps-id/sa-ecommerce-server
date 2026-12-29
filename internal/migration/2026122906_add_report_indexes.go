package migration

import "database/sql"

// reportIndexesMigration lets the reports (RFC 0014) read one period without
// scanning every order, purchase and return.
func reportIndexesMigration() Migration {
	return Migration{
		Version:     "2026122906",
		Description: "add indexes for reports by period",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE INDEX idx_orders_paid_at ON orders (paid_at) WHERE paid_at IS NOT NULL;
CREATE INDEX idx_orders_paid_cancelled ON orders (cancelled_at) WHERE paid_at IS NOT NULL AND cancelled_at IS NOT NULL;
CREATE INDEX idx_purchases_posted_date ON purchases (business_date) WHERE status = 'posted';
CREATE INDEX idx_purchase_returns_posted_date ON purchase_returns (business_date) WHERE status = 'posted';
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP INDEX IF EXISTS idx_purchase_returns_posted_date;
DROP INDEX IF EXISTS idx_purchases_posted_date;
DROP INDEX IF EXISTS idx_orders_paid_cancelled;
DROP INDEX IF EXISTS idx_orders_paid_at;
`)
		},
	}
}
