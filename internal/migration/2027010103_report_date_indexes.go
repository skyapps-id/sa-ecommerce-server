package migration

import "database/sql"

// reportDateIndexesMigration lets the reports of documents read only their
// period (RFC 0014).
func reportDateIndexesMigration() Migration {
	return Migration{
		Version:     "2027010103",
		Description: "index documents by date for the reports",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE INDEX idx_receivable_payments_date ON receivable_payments (business_date) WHERE status = 'posted';
CREATE INDEX idx_supplier_payments_date ON supplier_payments (business_date) WHERE status = 'posted';
CREATE INDEX idx_stock_adjustments_posted_date ON stock_adjustments (business_date) WHERE status = 'posted';
CREATE INDEX idx_stock_transfers_posted_date ON stock_transfers (business_date) WHERE status = 'posted';
CREATE INDEX idx_delivery_trips_started ON delivery_trips (started_at);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP INDEX idx_delivery_trips_started;
DROP INDEX idx_stock_transfers_posted_date;
DROP INDEX idx_stock_adjustments_posted_date;
DROP INDEX idx_supplier_payments_date;
DROP INDEX idx_receivable_payments_date;
`)
		},
	}
}
