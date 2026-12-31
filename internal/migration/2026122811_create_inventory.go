package migration

import "database/sql"

// inventoryMigration creates branches (RFC 0027) and the SA-POS stock model
// (RFC 0010): warehouses,
// stock cells per variant × warehouse × batch, a costed ledger and FIFO layers.
func inventoryMigration() Migration {
	return Migration{
		Version:     "2026122811",
		Description: "create branches, warehouses, stock and its ledger",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Branches (RFC 0027). The web store is one; every order ships from one branch.
CREATE TABLE branches (
    id         uuid        PRIMARY KEY,
    code       text        NOT NULL CHECK (code <> ''),
    name       text        NOT NULL CHECK (name <> ''),
    -- What shoppers read under a product.
    city       text        NOT NULL DEFAULT '',
    phone      text        NOT NULL DEFAULT '',
    is_hq      boolean     NOT NULL DEFAULT false,
    is_active  boolean     NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_branches_hq_active CHECK (NOT is_hq OR is_active)
);
CREATE UNIQUE INDEX uq_branches_code ON branches (upper(code));
CREATE UNIQUE INDEX uq_branches_hq ON branches (is_hq) WHERE is_hq;
INSERT INTO branches (id, code, name, is_hq, is_active) VALUES (gen_random_uuid(), 'PUSAT', 'Pusat', true, true);

-- Where a branch ships from, the areas its own courier serves, and pick-up.
CREATE TABLE branch_shipping (
    branch_id     uuid        PRIMARY KEY REFERENCES branches (id) ON DELETE CASCADE,
    origin        jsonb       NOT NULL DEFAULT '{}',
    store_courier jsonb       NOT NULL DEFAULT '{}',
    pickup        jsonb       NOT NULL DEFAULT '{}',
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- The branches an admin works in; NULL is all of them. Without a row there are
-- none. The Owner needs no row.
CREATE TABLE admin_branches (
    admin_id  uuid NOT NULL REFERENCES admins (id) ON DELETE CASCADE,
    branch_id uuid REFERENCES branches (id) ON DELETE CASCADE,
    CONSTRAINT uq_admin_branches UNIQUE NULLS NOT DISTINCT (admin_id, branch_id)
);
INSERT INTO admin_branches (admin_id) SELECT id FROM admins;

-- Warehouses (RFC 0010 §2). In each branch at most one ships online orders.
CREATE TABLE warehouses (
    id         uuid        PRIMARY KEY,
    branch_id  uuid        NOT NULL REFERENCES branches (id),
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
CREATE UNIQUE INDEX uq_warehouses_online ON warehouses (branch_id) WHERE is_online;
CREATE INDEX idx_warehouses_branch ON warehouses (branch_id);

INSERT INTO warehouses (id, branch_id, code, name, is_system, is_online)
SELECT gen_random_uuid(), id, 'UTAMA', 'Gudang Utama', true, true FROM branches WHERE is_hq;

-- A document belongs to its warehouse's branch: nobody says so, it follows.
CREATE FUNCTION branch_from_warehouse() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT branch_id INTO NEW.branch_id FROM warehouses WHERE id = NEW.warehouse_id;
    RETURN NEW;
END $$;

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
    notes             text          NOT NULL DEFAULT '',
    branch_id         uuid          NOT NULL REFERENCES branches (id)
);
CREATE TRIGGER trg_stock_movements_branch BEFORE INSERT ON stock_movements
    FOR EACH ROW EXECUTE FUNCTION branch_from_warehouse();
CREATE INDEX idx_stock_movements_branch ON stock_movements (branch_id, occurred_at DESC);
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

-- What the storefront may sell (RFC 0010 §8): per branch, its online warehouse
-- without expired batches. An order ships from one branch, so what a shopper
-- can buy is the largest of them, never the sum (RFC 0027 C4).
CREATE VIEW variant_branch_stock AS
SELECT b.variant_id,
       w.branch_id,
       SUM(b.qty_on_hand)  AS on_hand,
       SUM(b.qty_reserved) AS reserved,
       SUM(b.qty_on_hand - b.qty_reserved) AS available
FROM stock_balances b
JOIN warehouses w ON w.id = b.warehouse_id AND w.is_online
JOIN branches br ON br.id = w.branch_id AND br.is_active
LEFT JOIN stock_batches sb ON sb.id = b.batch_id
WHERE sb.id IS NULL OR sb.expiry_date >= (now() AT TIME ZONE 'Asia/Jakarta')::date
GROUP BY b.variant_id, w.branch_id;

CREATE VIEW variant_online_stock AS
SELECT DISTINCT ON (variant_id) variant_id, branch_id, on_hand, reserved, available
FROM variant_branch_stock
ORDER BY variant_id, available DESC, branch_id;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP VIEW IF EXISTS variant_online_stock;
DROP VIEW IF EXISTS variant_branch_stock;
DROP TABLE IF EXISTS stock_layer_consumptions;
DROP TABLE IF EXISTS stock_cost_layers;
DROP TABLE IF EXISTS stock_movements;
DROP TABLE IF EXISTS stock_balances;
DROP TABLE IF EXISTS stock_batches;
DROP TABLE IF EXISTS warehouses;
DROP TABLE IF EXISTS admin_branches;
DROP TABLE IF EXISTS branch_shipping;
DROP TABLE IF EXISTS branches;
DROP FUNCTION IF EXISTS branch_from_warehouse();
`)
		},
	}
}
