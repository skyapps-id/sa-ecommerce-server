package migration

import "database/sql"

// inventoryMigration creates the SA-POS stock model (RFC 0010): warehouses,
// stock cells per variant × warehouse × batch, a costed ledger and FIFO layers.
func inventoryMigration() Migration {
	return Migration{
		Version:     "2026122811",
		Description: "create warehouses, stock and its ledger",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Warehouses (RFC 0010 §2). Exactly one ships online orders.
CREATE TABLE warehouses (
    id         uuid        PRIMARY KEY,
    code       text        NOT NULL,
    name       text        NOT NULL,
    address    text        NOT NULL DEFAULT '',
    is_active  boolean     NOT NULL DEFAULT true,
    is_system  boolean     NOT NULL DEFAULT false,
    is_online  boolean     NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_warehouses_online_active CHECK (NOT is_online OR is_active)
);
CREATE UNIQUE INDEX uq_warehouses_code ON warehouses (upper(code));
CREATE UNIQUE INDEX uq_warehouses_online ON warehouses (is_online) WHERE is_online;

INSERT INTO warehouses (id, code, name, is_system, is_online)
VALUES (gen_random_uuid(), 'UTAMA', 'Gudang Utama', true, true);

-- Stock cells, ledger and FIFO layers (SA-POS RFC-003 §56).
CREATE TABLE stock_batches (
    id            uuid        PRIMARY KEY,
    variant_id    uuid        NOT NULL REFERENCES product_variants (id),
    batch_code    text        NOT NULL,
    expiry_date   date        NOT NULL,
    mfg_date      date,
    received_date date        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_stock_batches_code ON stock_batches (variant_id, lower(batch_code));
CREATE INDEX idx_stock_batches_expiry ON stock_batches (variant_id, expiry_date);
CREATE INDEX idx_stock_batches_expiry_date ON stock_batches (expiry_date) WHERE expiry_date IS NOT NULL;

CREATE TABLE stock_balances (
    id               uuid          PRIMARY KEY,
    variant_id       uuid          NOT NULL REFERENCES product_variants (id),
    warehouse_id     uuid          NOT NULL REFERENCES warehouses (id),
    batch_id         uuid          REFERENCES stock_batches (id),
    qty_on_hand      numeric(14,3) NOT NULL DEFAULT 0 CHECK (qty_on_hand >= 0),
    qty_reserved     numeric(14,3) NOT NULL DEFAULT 0 CHECK (qty_reserved >= 0),
    qty_available    numeric(14,3) GENERATED ALWAYS AS (qty_on_hand - qty_reserved) STORED,
    avg_cost         numeric(18,4) NOT NULL DEFAULT 0,
    last_movement_at timestamptz,
    updated_at       timestamptz   NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_stock_balances_cell ON stock_balances
    (variant_id, warehouse_id, COALESCE(batch_id, '00000000-0000-0000-0000-000000000000'::uuid));
CREATE INDEX idx_stock_balances_warehouse ON stock_balances (warehouse_id);

CREATE TABLE stock_movements (
    id                uuid          PRIMARY KEY,
    occurred_at       timestamptz   NOT NULL,
    business_date     date          NOT NULL,
    movement_type     text          NOT NULL CHECK (movement_type IN
                        ('receipt','issue','adjustment','return_in','return_out','transfer_in','transfer_out','reversal')),
    reference_type    text          NOT NULL,
    reference_id      uuid          NOT NULL,
    reference_number  text          NOT NULL DEFAULT '',
    reference_line_id uuid,
    variant_id        uuid          NOT NULL REFERENCES product_variants (id),
    warehouse_id      uuid          NOT NULL REFERENCES warehouses (id),
    batch_id          uuid          REFERENCES stock_batches (id),
    qty               numeric(14,3) NOT NULL,
    uom_id            uuid          NOT NULL REFERENCES units_of_measure (id),
    factor            numeric(18,6) NOT NULL,
    qty_base          numeric(14,3) NOT NULL,
    unit_cost         numeric(18,4) NOT NULL DEFAULT 0,
    total_cost        numeric(18,2) NOT NULL DEFAULT 0,
    balance_after     numeric(14,3) NOT NULL,
    reversal_of_id    uuid          UNIQUE REFERENCES stock_movements (id),
    user_id           uuid          REFERENCES admins (id),
    notes             text          NOT NULL DEFAULT ''
);
CREATE INDEX idx_stock_movements_variant ON stock_movements (variant_id, occurred_at DESC);
CREATE INDEX idx_stock_movements_occurred ON stock_movements (occurred_at DESC);
CREATE INDEX idx_stock_movements_business_date ON stock_movements (business_date);
CREATE INDEX idx_stock_movements_reference ON stock_movements (reference_type, reference_id);
CREATE INDEX idx_stock_movements_batch ON stock_movements (batch_id) WHERE batch_id IS NOT NULL;

CREATE TABLE stock_cost_layers (
    id                  uuid          PRIMARY KEY,
    variant_id          uuid          NOT NULL REFERENCES product_variants (id),
    warehouse_id        uuid          NOT NULL REFERENCES warehouses (id),
    batch_id            uuid          REFERENCES stock_batches (id),
    receipt_movement_id uuid          NOT NULL REFERENCES stock_movements (id),
    unit_cost           numeric(18,4) NOT NULL,
    qty_remaining       numeric(14,3) NOT NULL CHECK (qty_remaining >= 0),
    received_at         timestamptz   NOT NULL
);
CREATE INDEX idx_stock_cost_layers_fifo ON stock_cost_layers (variant_id, warehouse_id, batch_id, received_at)
    WHERE qty_remaining > 0;
CREATE INDEX idx_stock_cost_layers_receipt ON stock_cost_layers (receipt_movement_id);

CREATE TABLE stock_layer_consumptions (
    movement_id uuid          NOT NULL REFERENCES stock_movements (id),
    layer_id    uuid          NOT NULL REFERENCES stock_cost_layers (id),
    qty         numeric(14,3) NOT NULL CHECK (qty > 0),
    unit_cost   numeric(18,4) NOT NULL,
    PRIMARY KEY (movement_id, layer_id)
);
CREATE INDEX idx_stock_layer_consumptions_layer ON stock_layer_consumptions (layer_id);

-- What the storefront may sell (RFC 0010 §8): the online warehouse, without
-- expired batches.
CREATE VIEW variant_online_stock AS
SELECT b.variant_id,
       SUM(b.qty_on_hand)  AS on_hand,
       SUM(b.qty_reserved) AS reserved,
       SUM(b.qty_on_hand - b.qty_reserved) AS available
FROM stock_balances b
JOIN warehouses w ON w.id = b.warehouse_id AND w.is_online
LEFT JOIN stock_batches sb ON sb.id = b.batch_id
WHERE sb.id IS NULL OR sb.expiry_date >= (now() AT TIME ZONE 'Asia/Jakarta')::date
GROUP BY b.variant_id;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP VIEW IF EXISTS variant_online_stock;
DROP TABLE IF EXISTS stock_layer_consumptions;
DROP TABLE IF EXISTS stock_cost_layers;
DROP TABLE IF EXISTS stock_movements;
DROP TABLE IF EXISTS stock_balances;
DROP TABLE IF EXISTS stock_batches;
DROP TABLE IF EXISTS warehouses;
`)
		},
	}
}
