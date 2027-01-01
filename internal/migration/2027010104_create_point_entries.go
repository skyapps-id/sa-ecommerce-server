package migration

import "database/sql"

// pointEntriesMigration creates what customers earned points with (RFC 0015).
func pointEntriesMigration() Migration {
	return Migration{
		Version:     "2027010104",
		Description: "create loyalty point entries",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- An order earns once, when it completes; the year is that moment's (WIB). A
-- store sale earns once it is fully paid, and gives points back when goods
-- return or the payment is undone; rate is what one point cost then.
CREATE TABLE point_entries (
    id            uuid          PRIMARY KEY,
    customer_id   uuid          NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    order_id      uuid          UNIQUE REFERENCES orders (id) ON DELETE CASCADE,
    store_sale_id uuid          REFERENCES store_sales (id) ON DELETE CASCADE,
    rate          numeric(18,2) CHECK (rate > 0),
    year          int           NOT NULL,
    points        int           NOT NULL,
    created_at    timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_point_entries_source CHECK (
        CASE WHEN order_id IS NULL THEN store_sale_id IS NOT NULL AND rate IS NOT NULL AND points <> 0
             ELSE store_sale_id IS NULL AND points > 0 END)
);
CREATE INDEX idx_point_entries_customer ON point_entries (customer_id, year, created_at DESC);
CREATE INDEX idx_point_entries_store_sale ON point_entries (store_sale_id) WHERE store_sale_id IS NOT NULL;
CREATE INDEX idx_point_entries_created ON point_entries (created_at);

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
DROP TABLE IF EXISTS point_entries;
DELETE FROM customer_points;
`)
		},
	}
}
