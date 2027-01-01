package migration

import "database/sql"

// The version skips 2026122906–09: early databases already recorded those for
// migrations that have since been merged into the ones above.
func loyaltyMigration() Migration {
	return Migration{
		Version:     "2026122910",
		Description: "create loyalty points",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Loyalty points (RFC 0015). What earned them is in point_entries, created
-- after the store sales it refers to (2027010104).
-- Points per customer and year. A new year starts without a row, so points
-- reset by themselves and past years stay readable.
CREATE TABLE customer_points (
    customer_id uuid NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    year        int  NOT NULL,
    points      int  NOT NULL CHECK (points >= 0),
    PRIMARY KEY (customer_id, year)
);

-- The admin's customer list is newest first.
CREATE INDEX idx_customers_created ON customers (created_at DESC, id DESC);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP INDEX IF EXISTS idx_customers_created;
DROP TABLE IF EXISTS customer_points;
`)
		},
	}
}
