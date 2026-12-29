package migration

import "database/sql"

// inventoryMigration moves stock to the SA-POS model (RFC 0010): units,
// warehouses, stock cells per variant × warehouse × batch, a costed ledger,
// FIFO layers, numbered stock documents and order reservations per cell.
func inventoryMigration() Migration {
	return Migration{
		Version:     "2026122901",
		Description: "create inventory (SA-POS stock model)",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Units (RFC 0010 §1). Stock is always in the variant's base unit; other
-- units carry a factor to it and are used by stock documents and purchases.
CREATE TABLE units_of_measure (
    id            uuid        PRIMARY KEY,
    code          text        NOT NULL,
    name          text        NOT NULL,
    allow_decimal boolean     NOT NULL DEFAULT false,
    is_active     boolean     NOT NULL DEFAULT true,
    is_system     boolean     NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_units_of_measure_code ON units_of_measure (upper(code));

INSERT INTO units_of_measure (id, code, name, allow_decimal, is_system) VALUES
    (gen_random_uuid(), 'PCS', 'Pieces', false, true),
    (gen_random_uuid(), 'PAK', 'Pak', false, true),
    (gen_random_uuid(), 'DUS', 'Dus', false, true),
    (gen_random_uuid(), 'LUSIN', 'Lusin', false, true),
    (gen_random_uuid(), 'BTL', 'Botol', false, true),
    (gen_random_uuid(), 'SACHET', 'Sachet', false, true),
    (gen_random_uuid(), 'BOX', 'Box', false, true),
    (gen_random_uuid(), 'KG', 'Kilogram', true, true),
    (gen_random_uuid(), 'G', 'Gram', true, true),
    (gen_random_uuid(), 'L', 'Liter', true, true),
    (gen_random_uuid(), 'ML', 'Mililiter', true, true),
    (gen_random_uuid(), 'M', 'Meter', true, true);

ALTER TABLE product_variants ADD COLUMN uom_id uuid REFERENCES units_of_measure (id);
UPDATE product_variants SET uom_id = (SELECT id FROM units_of_measure WHERE code = 'PCS');
ALTER TABLE product_variants ALTER COLUMN uom_id SET NOT NULL;

CREATE TABLE product_variant_units (
    id         uuid          PRIMARY KEY,
    variant_id uuid          NOT NULL REFERENCES product_variants (id) ON DELETE CASCADE,
    uom_id     uuid          NOT NULL REFERENCES units_of_measure (id),
    factor     numeric(18,6) NOT NULL CHECK (factor > 0),
    created_at timestamptz   NOT NULL DEFAULT now(),
    updated_at timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_product_variant_units UNIQUE (variant_id, uom_id)
);

-- Cost method and lot tracking lock once the product has movements (RFC 0010 §5–6).
ALTER TABLE products
    ADD COLUMN cost_method    text          NOT NULL DEFAULT 'average' CHECK (cost_method IN ('average','fifo')),
    ADD COLUMN is_lot_tracked boolean       NOT NULL DEFAULT false,
    ADD COLUMN min_stock_qty  numeric(14,3) CHECK (min_stock_qty IS NULL OR min_stock_qty >= 0);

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

ALTER TABLE stock_movements RENAME TO stock_movements_legacy;
ALTER INDEX idx_stock_movements_variant_id RENAME TO idx_stock_movements_legacy_variant_id;
ALTER TABLE stock_movements_legacy RENAME CONSTRAINT stock_movements_pkey TO stock_movements_legacy_pkey;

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

-- Document numbering (SA-POS RFC-003 Bagian 3).
CREATE TABLE document_number_configs (
    doc_type     text        PRIMARY KEY,
    prefix       text        NOT NULL CHECK (length(prefix) <= 15),
    format       text        NOT NULL DEFAULT '{PREFIX}-{YYYY}-{SEQ}' CHECK (position('{SEQ}' in format) > 0),
    padding      smallint    NOT NULL DEFAULT 5 CHECK (padding BETWEEN 1 AND 9),
    start_number integer     NOT NULL DEFAULT 1 CHECK (start_number >= 0),
    increment_by integer     NOT NULL DEFAULT 1 CHECK (increment_by >= 1),
    reset_period text        NOT NULL DEFAULT 'yearly' CHECK (reset_period IN ('daily','monthly','yearly','never')),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE document_sequences (
    doc_type    text        NOT NULL REFERENCES document_number_configs (doc_type),
    period_key  text        NOT NULL,
    last_number integer     NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (doc_type, period_key)
);
INSERT INTO document_number_configs (doc_type, prefix) VALUES
    ('STOCK_ADJUSTMENT', 'ADJ'),
    ('STOCK_OPNAME', 'OPN'),
    ('STOCK_TRANSFER', 'TRF');

-- Stock documents: header + lines, draft → posted / cancelled (SA-POS §54).
CREATE TABLE stock_adjustments (
    id            uuid        PRIMARY KEY,
    number        text        UNIQUE,
    warehouse_id  uuid        NOT NULL REFERENCES warehouses (id),
    business_date date        NOT NULL,
    status        text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
    notes         text        NOT NULL DEFAULT '',
    created_by    uuid        REFERENCES admins (id),
    posted_by     uuid        REFERENCES admins (id),
    posted_at     timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_stock_adjustments_list ON stock_adjustments (created_at DESC);
CREATE TABLE stock_adjustment_lines (
    id                  uuid          PRIMARY KEY,
    stock_adjustment_id uuid          NOT NULL REFERENCES stock_adjustments (id) ON DELETE CASCADE,
    line_number         smallint      NOT NULL,
    variant_id          uuid          NOT NULL REFERENCES product_variants (id),
    batch_id            uuid          REFERENCES stock_batches (id),
    uom_id              uuid          NOT NULL REFERENCES units_of_measure (id),
    factor              numeric(18,6) NOT NULL,
    reason              text          NOT NULL CHECK (reason IN ('opening','found','loss','damage','scrap','expiry')),
    qty                 numeric(14,3) NOT NULL CHECK (qty <> 0),
    unit_cost           numeric(18,4),
    notes               text          NOT NULL DEFAULT '',
    CONSTRAINT uq_stock_adjustment_lines UNIQUE (stock_adjustment_id, line_number)
);

CREATE TABLE stock_opnames (
    id            uuid        PRIMARY KEY,
    number        text        UNIQUE,
    warehouse_id  uuid        NOT NULL REFERENCES warehouses (id),
    business_date date        NOT NULL,
    scope         text        NOT NULL CHECK (scope IN ('all','category','items')),
    category_id   uuid        REFERENCES categories (id),
    status        text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
    notes         text        NOT NULL DEFAULT '',
    created_by    uuid        REFERENCES admins (id),
    posted_by     uuid        REFERENCES admins (id),
    posted_at     timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_stock_opnames_scope CHECK ((scope = 'category') = (category_id IS NOT NULL))
);
CREATE INDEX idx_stock_opnames_list ON stock_opnames (created_at DESC);
CREATE TABLE stock_opname_lines (
    id              uuid          PRIMARY KEY,
    stock_opname_id uuid          NOT NULL REFERENCES stock_opnames (id) ON DELETE CASCADE,
    variant_id      uuid          NOT NULL REFERENCES product_variants (id),
    batch_id        uuid          REFERENCES stock_batches (id),
    uom_id          uuid          NOT NULL REFERENCES units_of_measure (id),
    factor          numeric(18,6) NOT NULL,
    system_qty      numeric(14,3) NOT NULL,
    counted_qty     numeric(14,3) NOT NULL CHECK (counted_qty >= 0),
    diff_qty        numeric(14,3) GENERATED ALWAYS AS (counted_qty - system_qty) STORED,
    counted_at      timestamptz   NOT NULL,
    counted_by      uuid          REFERENCES admins (id),
    unit_cost       numeric(18,4)
);
CREATE UNIQUE INDEX uq_stock_opname_lines_cell ON stock_opname_lines
    (stock_opname_id, variant_id, COALESCE(batch_id, '00000000-0000-0000-0000-000000000000'::uuid));

CREATE TABLE stock_transfers (
    id                  uuid        PRIMARY KEY,
    number              text        UNIQUE,
    source_warehouse_id uuid        NOT NULL REFERENCES warehouses (id),
    dest_warehouse_id   uuid        NOT NULL REFERENCES warehouses (id),
    business_date       date        NOT NULL,
    status              text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
    notes               text        NOT NULL DEFAULT '',
    created_by          uuid        REFERENCES admins (id),
    posted_by           uuid        REFERENCES admins (id),
    posted_at           timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_stock_transfers_warehouses CHECK (source_warehouse_id <> dest_warehouse_id)
);
CREATE INDEX idx_stock_transfers_list ON stock_transfers (created_at DESC);
CREATE TABLE stock_transfer_lines (
    id                uuid          PRIMARY KEY,
    stock_transfer_id uuid          NOT NULL REFERENCES stock_transfers (id) ON DELETE CASCADE,
    line_number       smallint      NOT NULL,
    variant_id        uuid          NOT NULL REFERENCES product_variants (id),
    batch_id          uuid          REFERENCES stock_batches (id),
    uom_id            uuid          NOT NULL REFERENCES units_of_measure (id),
    factor            numeric(18,6) NOT NULL,
    qty               numeric(14,3) NOT NULL CHECK (qty > 0),
    unit_cost         numeric(18,4),
    CONSTRAINT uq_stock_transfer_lines UNIQUE (stock_transfer_id, line_number)
);

-- Online orders (RFC 0010 §7): the cells each item holds, and its cost of goods.
ALTER TABLE order_items ADD COLUMN cogs_amount numeric(18,2);
CREATE TABLE order_item_allocations (
    id            uuid          PRIMARY KEY,
    order_item_id uuid          NOT NULL REFERENCES order_items (id) ON DELETE CASCADE,
    variant_id    uuid          NOT NULL REFERENCES product_variants (id),
    warehouse_id  uuid          NOT NULL REFERENCES warehouses (id),
    batch_id      uuid          REFERENCES stock_batches (id),
    qty_base      numeric(14,3) NOT NULL CHECK (qty_base > 0)
);
CREATE INDEX idx_order_item_allocations_item ON order_item_allocations (order_item_id);
CREATE INDEX idx_order_item_allocations_warehouse ON order_item_allocations (warehouse_id);

-- Carry the stock over: one posted opening adjustment in the main warehouse,
-- at cost 0 (the real cost is not known yet), and the reservations of
-- unpaid orders.
INSERT INTO stock_balances (id, variant_id, warehouse_id, qty_on_hand, qty_reserved, last_movement_at)
SELECT gen_random_uuid(), v.id, w.id, v.stock_on_hand, v.stock_reserved, now()
FROM product_variants v CROSS JOIN warehouses w
WHERE w.is_online AND (v.stock_on_hand > 0 OR v.stock_reserved > 0);

INSERT INTO stock_adjustments (id, number, warehouse_id, business_date, status, notes, posted_at)
SELECT gen_random_uuid(), 'ADJ-' || to_char(now() AT TIME ZONE 'Asia/Jakarta', 'YYYY') || '-00001', w.id,
       (now() AT TIME ZONE 'Asia/Jakarta')::date, 'posted', 'Stok awal dari data sebelum modul inventori', now()
FROM warehouses w
WHERE w.is_online AND EXISTS (SELECT 1 FROM product_variants WHERE stock_on_hand > 0);

INSERT INTO document_sequences (doc_type, period_key, last_number)
SELECT 'STOCK_ADJUSTMENT', to_char(now() AT TIME ZONE 'Asia/Jakarta', 'YYYY'), 1
WHERE EXISTS (SELECT 1 FROM stock_adjustments);

INSERT INTO stock_adjustment_lines (id, stock_adjustment_id, line_number, variant_id, uom_id, factor, reason, qty, unit_cost)
SELECT gen_random_uuid(), a.id, row_number() OVER (ORDER BY v.created_at, v.id), v.id, v.uom_id, 1, 'opening', v.stock_on_hand, 0
FROM product_variants v CROSS JOIN stock_adjustments a
WHERE v.stock_on_hand > 0;

INSERT INTO stock_movements (id, occurred_at, business_date, movement_type, reference_type, reference_id,
    reference_number, reference_line_id, variant_id, warehouse_id, qty, uom_id, factor, qty_base, unit_cost,
    total_cost, balance_after, notes)
SELECT gen_random_uuid(), a.posted_at, a.business_date, 'adjustment', 'stock_adjustment', a.id, a.number, l.id,
       l.variant_id, a.warehouse_id, l.qty, l.uom_id, 1, l.qty, 0, 0, l.qty, ''
FROM stock_adjustment_lines l JOIN stock_adjustments a ON a.id = l.stock_adjustment_id;

INSERT INTO order_item_allocations (id, order_item_id, variant_id, warehouse_id, qty_base)
SELECT gen_random_uuid(), oi.id, oi.variant_id, w.id, oi.quantity
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
CROSS JOIN warehouses w
WHERE w.is_online AND o.status = 'PENDING_PAYMENT';

ALTER TABLE product_variants DROP CONSTRAINT ck_product_variants_stock;
ALTER TABLE product_variants DROP COLUMN stock_on_hand, DROP COLUMN stock_reserved;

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
ALTER TABLE product_variants ADD COLUMN stock_on_hand integer NOT NULL DEFAULT 0,
    ADD COLUMN stock_reserved integer NOT NULL DEFAULT 0;
UPDATE product_variants v SET
    stock_on_hand  = COALESCE((SELECT floor(SUM(b.qty_on_hand))  FROM stock_balances b JOIN warehouses w ON w.id = b.warehouse_id AND w.is_online WHERE b.variant_id = v.id), 0),
    stock_reserved = COALESCE((SELECT floor(SUM(b.qty_reserved)) FROM stock_balances b JOIN warehouses w ON w.id = b.warehouse_id AND w.is_online WHERE b.variant_id = v.id), 0);
ALTER TABLE product_variants ADD CONSTRAINT ck_product_variants_stock CHECK (stock_reserved >= 0 AND stock_on_hand >= stock_reserved);
DROP TABLE IF EXISTS order_item_allocations;
ALTER TABLE order_items DROP COLUMN IF EXISTS cogs_amount;
DROP TABLE IF EXISTS stock_transfer_lines;
DROP TABLE IF EXISTS stock_transfers;
DROP TABLE IF EXISTS stock_opname_lines;
DROP TABLE IF EXISTS stock_opnames;
DROP TABLE IF EXISTS stock_adjustment_lines;
DROP TABLE IF EXISTS stock_adjustments;
DROP TABLE IF EXISTS document_sequences;
DROP TABLE IF EXISTS document_number_configs;
DROP TABLE IF EXISTS stock_layer_consumptions;
DROP TABLE IF EXISTS stock_cost_layers;
DROP TABLE IF EXISTS stock_movements;
ALTER TABLE stock_movements_legacy RENAME CONSTRAINT stock_movements_legacy_pkey TO stock_movements_pkey;
ALTER INDEX idx_stock_movements_legacy_variant_id RENAME TO idx_stock_movements_variant_id;
ALTER TABLE stock_movements_legacy RENAME TO stock_movements;
DROP TABLE IF EXISTS stock_balances;
DROP TABLE IF EXISTS stock_batches;
DROP TABLE IF EXISTS warehouses;
ALTER TABLE products DROP COLUMN IF EXISTS cost_method, DROP COLUMN IF EXISTS is_lot_tracked, DROP COLUMN IF EXISTS min_stock_qty;
DROP TABLE IF EXISTS product_variant_units;
ALTER TABLE product_variants DROP COLUMN IF EXISTS uom_id;
DROP TABLE IF EXISTS units_of_measure;
`)
		},
	}
}
