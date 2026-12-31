package migration

import "database/sql"

// storeDeliveryMigration creates the store's own drivers, their trips and cash
// on delivery (RFC 0023).
func storeDeliveryMigration() Migration {
	return Migration{
		Version:     "2026123013",
		Description: "create store delivery trips and cash on delivery",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Orders paid at the door.
CREATE TABLE order_cods (
    order_id   uuid        PRIMARY KEY REFERENCES orders (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE delivery_drivers (
    admin_id   uuid        PRIMARY KEY REFERENCES admins (id) ON DELETE CASCADE,
    branch_id  uuid        NOT NULL REFERENCES branches (id),
    phone      text        NOT NULL CHECK (phone <> ''),
    vehicle    text        NOT NULL CHECK (vehicle IN ('motorcycle', 'car', 'van')),
    plate_no   text        NOT NULL DEFAULT '',
    is_active  boolean     NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE delivery_trips (
    id          uuid        PRIMARY KEY,
    number      text        NOT NULL UNIQUE,
    driver_id   uuid        NOT NULL REFERENCES delivery_drivers (admin_id),
    branch_id   uuid        NOT NULL REFERENCES branches (id),
    status      text        NOT NULL DEFAULT 'assigned' CHECK (status IN ('assigned', 'on_road', 'done', 'cancelled')),
    notes       text        NOT NULL DEFAULT '',
    created_by  uuid        REFERENCES admins (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    started_at  timestamptz,
    finished_at timestamptz
);
-- Ids are UUIDv7: their order is the order in time.
CREATE INDEX idx_delivery_trips_status ON delivery_trips (status, id DESC);
CREATE INDEX idx_delivery_trips_branch ON delivery_trips (branch_id, id DESC);
CREATE INDEX idx_delivery_drivers_branch ON delivery_drivers (branch_id);
CREATE INDEX idx_delivery_trips_driver ON delivery_trips (driver_id, id DESC);

CREATE TABLE delivery_stops (
    id            uuid        PRIMARY KEY,
    trip_id       uuid        NOT NULL REFERENCES delivery_trips (id) ON DELETE CASCADE,
    order_id      uuid        NOT NULL REFERENCES orders (id),
    seq           integer     NOT NULL,
    status        text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'heading', 'delivered', 'failed')),
    fail_reason   text        NOT NULL DEFAULT '',
    note          text        NOT NULL DEFAULT '',
    receiver_name text        NOT NULL DEFAULT '',
    photo_url     text        NOT NULL DEFAULT '',
    finished_at   timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (trip_id, order_id),
    CHECK ((status IN ('delivered', 'failed')) = (finished_at IS NOT NULL))
);
CREATE INDEX idx_delivery_stops_order ON delivery_stops (order_id, id DESC);
-- One destination at a time, and an order arrives once.
CREATE UNIQUE INDEX uq_delivery_stops_heading ON delivery_stops (trip_id) WHERE status = 'heading';
CREATE UNIQUE INDEX uq_delivery_stops_delivered ON delivery_stops (order_id) WHERE status = 'delivered';
CREATE TRIGGER trg_delivery_stops_event AFTER INSERT OR UPDATE ON delivery_stops
    FOR EACH ROW EXECUTE FUNCTION notify_order_event();

-- Apart from the trip, so a phone reporting where it is waits for nobody.
CREATE TABLE delivery_positions (
    trip_id    uuid             PRIMARY KEY REFERENCES delivery_trips (id) ON DELETE CASCADE,
    latitude   double precision NOT NULL,
    longitude  double precision NOT NULL,
    accuracy   double precision NOT NULL DEFAULT 0,
    updated_at timestamptz      NOT NULL
);

-- What the store's own courier may bring, for the trip form.
CREATE INDEX idx_orders_store_delivery ON orders (created_at) WHERE courier_code = 'store' AND status IN ('PROCESSING', 'SHIPPED');

-- An unpaid COD order took stock too: what did not come back is written off.
CREATE TRIGGER ledger_enqueue_cancelled_unpaid AFTER UPDATE OF status ON orders
    FOR EACH ROW WHEN (NEW.paid_at IS NULL AND OLD.status IN ('CONFIRMED', 'PROCESSING', 'SHIPPED'))
    EXECUTE FUNCTION ledger_enqueue_status('order_cancelled', 'CANCELLED');

INSERT INTO document_number_configs (doc_type, prefix) VALUES ('DELIVERY_TRIP', 'JLN') ON CONFLICT DO NOTHING;
INSERT INTO roles (id, code, name, permissions) VALUES (gen_random_uuid(), 'courier', 'Kurir', '["delivery.drive"]')
    ON CONFLICT DO NOTHING;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DELETE FROM admin_roles WHERE role_id IN (SELECT id FROM roles WHERE code = 'courier');
DELETE FROM roles WHERE code = 'courier';
DELETE FROM document_sequences WHERE doc_type = 'DELIVERY_TRIP';
DELETE FROM document_number_configs WHERE doc_type = 'DELIVERY_TRIP';
DROP TRIGGER IF EXISTS ledger_enqueue_cancelled_unpaid ON orders;
DROP INDEX IF EXISTS idx_orders_store_delivery;
DROP TABLE IF EXISTS delivery_positions;
DROP TABLE IF EXISTS delivery_stops;
DROP TABLE IF EXISTS delivery_trips;
DROP TABLE IF EXISTS delivery_drivers;
DROP TABLE IF EXISTS order_cods;
`)
		},
	}
}
