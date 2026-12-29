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
-- Loyalty points (RFC 0015): what each completed order earned. An order earns
-- once; the year is the one it completed in (WIB).
CREATE TABLE point_entries (
    id          uuid        PRIMARY KEY,
    customer_id uuid        NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    order_id    uuid        NOT NULL UNIQUE REFERENCES orders (id) ON DELETE CASCADE,
    year        int         NOT NULL,
    points      int         NOT NULL CHECK (points > 0),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_point_entries_customer ON point_entries (customer_id, year, created_at DESC);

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

-- Orders completed before points existed, at the default rate (Rp 10.000 a point).
INSERT INTO point_entries (id, customer_id, order_id, year, points, created_at)
SELECT gen_random_uuid(), customer_id, id, extract(year FROM completed_at AT TIME ZONE 'Asia/Jakarta')::int,
       floor((subtotal - discount) / 10000)::int, completed_at
FROM orders
WHERE status = 'COMPLETED' AND completed_at IS NOT NULL AND customer_id IS NOT NULL AND subtotal - discount >= 10000;

INSERT INTO customer_points (customer_id, year, points)
SELECT customer_id, year, sum(points) FROM point_entries GROUP BY customer_id, year;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP INDEX IF EXISTS idx_customers_created;
DROP TABLE IF EXISTS customer_points;
DROP TABLE IF EXISTS point_entries;
`)
		},
	}
}
