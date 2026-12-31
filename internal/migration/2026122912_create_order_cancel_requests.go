package migration

import "database/sql"

func orderCancelRequestsMigration() Migration {
	return Migration{
		Version:     "2026122912",
		Description: "create order cancel requests and order event notifications",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- A shopper asks to cancel an order the store is already packing; the store
-- answers (RFC 0004 §4). One request per order: a refusal is final.
CREATE TABLE order_cancel_requests (
    order_id   uuid        PRIMARY KEY REFERENCES orders (id) ON DELETE CASCADE,
    status     text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    reason     text        NOT NULL CHECK (reason <> ''),
    -- Why the store refused; the shopper reads it.
    answer     text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    decided_at timestamptz,
    decided_by uuid,
    CHECK ((status = 'pending') = (decided_at IS NULL))
);
-- Only the few that wait for an answer: the admin's filter and its count.
CREATE INDEX idx_order_cancel_requests_pending ON order_cancel_requests (created_at) WHERE status = 'pending';

-- Order pages listen for changes (RFC 0004 §4, "Perubahan status langsung").
-- The payload is the order's id; PostgreSQL sends it when the transaction
-- commits, once however many rows changed.
CREATE FUNCTION notify_order_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'orders' THEN
        PERFORM pg_notify('order_events', NEW.id::text);
    ELSE
        PERFORM pg_notify('order_events', NEW.order_id::text);
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER trg_orders_event AFTER UPDATE ON orders
    FOR EACH ROW WHEN (OLD.status <> NEW.status OR OLD.needs_refund <> NEW.needs_refund)
    EXECUTE FUNCTION notify_order_event();
-- A payment is about every order on its bill.
CREATE FUNCTION notify_payment_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('order_events', order_id::text) FROM payment_orders WHERE payment_id = NEW.id;
    RETURN NULL;
END $$;
CREATE TRIGGER trg_payments_event AFTER UPDATE ON payments
    FOR EACH ROW EXECUTE FUNCTION notify_payment_event();
CREATE TRIGGER trg_payment_orders_event AFTER INSERT ON payment_orders
    FOR EACH ROW EXECUTE FUNCTION notify_order_event();
CREATE TRIGGER trg_shipments_event AFTER INSERT OR UPDATE ON shipments
    FOR EACH ROW EXECUTE FUNCTION notify_order_event();
CREATE TRIGGER trg_order_cancel_requests_event AFTER INSERT OR UPDATE ON order_cancel_requests
    FOR EACH ROW EXECUTE FUNCTION notify_order_event();
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS order_cancel_requests;
DROP TRIGGER IF EXISTS trg_shipments_event ON shipments;
DROP TRIGGER IF EXISTS trg_payment_orders_event ON payment_orders;
DROP TRIGGER IF EXISTS trg_payments_event ON payments;
DROP FUNCTION IF EXISTS notify_payment_event();
DROP TRIGGER IF EXISTS trg_orders_event ON orders;
DROP FUNCTION IF EXISTS notify_order_event();
`)
		},
	}
}
