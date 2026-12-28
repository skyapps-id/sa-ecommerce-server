package migration

import "database/sql"

func shipmentsMigration() Migration {
	return Migration{
		Version:     "2026122810",
		Description: "create shipments, add order fulfilment timestamps",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- When each step of fulfilment happened (RFC 0004 §4, M5). delivered_at is
-- also when a pick-up order was collected.
ALTER TABLE orders
    ADD COLUMN processing_at timestamptz,
    ADD COLUMN shipped_at    timestamptz,
    ADD COLUMN delivered_at  timestamptz,
    ADD COLUMN completed_at  timestamptz,
    ADD COLUMN cancel_reason text NOT NULL DEFAULT '';

-- Orders from before: take each time from the first history row that reached it.
UPDATE orders o SET
    processing_at = (SELECT min(created_at) FROM order_status_histories h WHERE h.order_id = o.id AND h.to_status = 'PROCESSING'),
    shipped_at    = (SELECT min(created_at) FROM order_status_histories h WHERE h.order_id = o.id AND h.to_status = 'SHIPPED'),
    delivered_at  = (SELECT min(created_at) FROM order_status_histories h WHERE h.order_id = o.id AND h.to_status = 'DELIVERED'),
    completed_at  = (SELECT min(created_at) FROM order_status_histories h WHERE h.order_id = o.id AND h.to_status = 'COMPLETED')
WHERE o.status IN ('PROCESSING', 'SHIPPED', 'DELIVERED', 'COMPLETED');

-- The auto-complete worker scans delivered orders only.
CREATE INDEX idx_orders_delivered ON orders (delivered_at) WHERE status = 'DELIVERED';
-- The admin "needs refund" list.
CREATE INDEX idx_orders_needs_refund ON orders (created_at DESC) WHERE needs_refund;

-- One shipment per order (RFC 0004 §6): the courier that carries it and its
-- tracking number, typed by the admin. The store's own courier may have none.
CREATE TABLE shipments (
    id           uuid        PRIMARY KEY,
    order_id     uuid        NOT NULL UNIQUE REFERENCES orders (id) ON DELETE CASCADE,
    courier_code text        NOT NULL,
    courier_name text        NOT NULL,
    service_name text        NOT NULL DEFAULT '',
    tracking_no  text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_shipments_tracking ON shipments (tracking_no) WHERE tracking_no <> '';
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS shipments;
DROP INDEX IF EXISTS idx_orders_needs_refund;
DROP INDEX IF EXISTS idx_orders_delivered;
ALTER TABLE orders
    DROP COLUMN IF EXISTS cancel_reason,
    DROP COLUMN IF EXISTS completed_at,
    DROP COLUMN IF EXISTS delivered_at,
    DROP COLUMN IF EXISTS shipped_at,
    DROP COLUMN IF EXISTS processing_at;
`)
		},
	}
}
