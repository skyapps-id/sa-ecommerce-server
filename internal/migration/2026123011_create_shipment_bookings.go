package migration

import "database/sql"

// shipmentBookingsMigration creates the parcels a courier was asked to
// collect through the shipping provider (RFC 0022 §4).
func shipmentBookingsMigration() Migration {
	return Migration{
		Version:     "2026123011",
		Description: "create shipment bookings",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE shipment_bookings (
    id           uuid          PRIMARY KEY,
    order_id     uuid          NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    provider     text          NOT NULL,
    -- Ours, sent with the request: asking again under it books nothing twice.
    reference    text          NOT NULL,
    -- Theirs; empty until they answered.
    provider_ref text          NOT NULL DEFAULT '',
    -- requested: asked, answer not known yet.
    status       text          NOT NULL CHECK (status IN ('requested', 'booked', 'picked_up', 'delivered', 'returned', 'cancelled', 'failed')),
    tracking_no  text          NOT NULL DEFAULT '',
    -- What the provider charges the store.
    price        numeric(18,2) NOT NULL DEFAULT 0,
    pickup_at    timestamptz,
    track_url    text          NOT NULL DEFAULT '',
    -- Why it failed or was cancelled.
    error        text          NOT NULL DEFAULT '',
    created_by   uuid          REFERENCES admins (id) ON DELETE SET NULL,
    checked_at   timestamptz   NOT NULL DEFAULT now(),
    created_at   timestamptz   NOT NULL DEFAULT now(),
    updated_at   timestamptz   NOT NULL DEFAULT now(),
    UNIQUE (provider, reference)
);

-- One courier per order at a time.
CREATE UNIQUE INDEX uq_shipment_bookings_order ON shipment_bookings (order_id) WHERE status NOT IN ('cancelled', 'failed');
CREATE INDEX idx_shipment_bookings_order ON shipment_bookings (order_id, created_at DESC);
CREATE INDEX idx_shipment_bookings_ref ON shipment_bookings (provider, provider_ref) WHERE provider_ref <> '';
CREATE INDEX idx_shipment_bookings_tracking ON shipment_bookings (tracking_no) WHERE tracking_no <> '';
-- The ones the worker asks the provider about.
CREATE INDEX idx_shipment_bookings_open ON shipment_bookings (checked_at) WHERE status IN ('booked', 'picked_up');

CREATE TRIGGER trg_shipment_bookings_event AFTER INSERT OR UPDATE OF status, tracking_no ON shipment_bookings
    FOR EACH ROW EXECUTE FUNCTION notify_order_event();

-- Attempts the worker asks the gateway about.
CREATE INDEX idx_payments_unsettled ON payments (created_at) WHERE status IN ('pending', 'expired');
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP INDEX IF EXISTS idx_payments_unsettled;
DROP TABLE IF EXISTS shipment_bookings;`)
		},
	}
}
