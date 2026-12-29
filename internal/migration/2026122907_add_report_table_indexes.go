package migration

import "database/sql"

// reportTableIndexesMigration lets the payment, refund, cash and opname
// reports (RFC 0014 §6) read one period only.
func reportTableIndexesMigration() Migration {
	return Migration{
		Version:     "2026122907",
		Description: "add indexes for table reports by period",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE INDEX idx_payments_paid_date ON payments (paid_date) WHERE status = 'paid';
CREATE INDEX idx_order_refunds_date ON order_refunds (refund_date);
CREATE INDEX idx_cash_account_entries_date ON cash_account_entries (business_date);
CREATE INDEX idx_stock_opnames_posted_date ON stock_opnames (business_date) WHERE status = 'posted';
CREATE INDEX idx_stock_batches_expiry_date ON stock_batches (expiry_date) WHERE expiry_date IS NOT NULL;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP INDEX IF EXISTS idx_stock_batches_expiry_date;
DROP INDEX IF EXISTS idx_stock_opnames_posted_date;
DROP INDEX IF EXISTS idx_cash_account_entries_date;
DROP INDEX IF EXISTS idx_order_refunds_date;
DROP INDEX IF EXISTS idx_payments_paid_date;
`)
		},
	}
}
