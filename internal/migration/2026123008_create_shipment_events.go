package migration

import "database/sql"

// shipmentEventsMigration creates the steps of a parcel between the store and
// the door, as the courier reports them (RFC 0004 §6).
func shipmentEventsMigration() Migration {
	return Migration{
		Version:     "2026123008",
		Description: "create shipment events",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE shipment_events (
    id          uuid        PRIMARY KEY,
    order_id    uuid        NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    -- The number it was reported for: correcting a wrong number leaves the
    -- other parcel's steps behind.
    tracking_no text        NOT NULL DEFAULT '',
    -- Arrival is the order's own status, not a row here.
    status      text        NOT NULL CHECK (status IN ('picked_up', 'in_transit', 'out_for_delivery', 'delivery_failed')),
    location    text        NOT NULL DEFAULT '',
    note        text        NOT NULL DEFAULT '',
    source      text        NOT NULL CHECK (source IN ('courier', 'admin')),
    admin_id    uuid        REFERENCES admins (id) ON DELETE SET NULL,
    happened_at timestamptz NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    -- Couriers send the same report more than once.
    UNIQUE (order_id, tracking_no, status, location, happened_at)
);

CREATE TRIGGER trg_shipment_events_event AFTER INSERT ON shipment_events
    FOR EACH ROW EXECUTE FUNCTION notify_order_event();
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `DROP TABLE IF EXISTS shipment_events;`)
		},
	}
}
