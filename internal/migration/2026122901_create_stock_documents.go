package migration

import "database/sql"

func stockDocumentsMigration() Migration {
	return Migration{
		Version:     "2026122901",
		Description: "create stock adjustments, opnames and transfers",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Stock documents: header + lines, draft → posted / cancelled (SA-POS §54).
CREATE TABLE stock_adjustments (
    id            uuid        PRIMARY KEY,
    number        text        UNIQUE,
    warehouse_id  uuid        NOT NULL REFERENCES warehouses (id),
    branch_id     uuid        NOT NULL REFERENCES branches (id),
    business_date date        NOT NULL,
    status        text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
    notes         text        NOT NULL DEFAULT '',
    created_by    uuid        REFERENCES admins (id),
    posted_by     uuid        REFERENCES admins (id),
    posted_at     timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER trg_stock_adjustments_branch BEFORE INSERT OR UPDATE OF warehouse_id ON stock_adjustments
    FOR EACH ROW EXECUTE FUNCTION branch_from_warehouse();
CREATE INDEX idx_stock_adjustments_branch ON stock_adjustments (branch_id, created_at DESC);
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
    branch_id     uuid        NOT NULL REFERENCES branches (id),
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
CREATE TRIGGER trg_stock_opnames_branch BEFORE INSERT OR UPDATE OF warehouse_id ON stock_opnames
    FOR EACH ROW EXECUTE FUNCTION branch_from_warehouse();
CREATE INDEX idx_stock_opnames_branch ON stock_opnames (branch_id, created_at DESC);
CREATE INDEX idx_stock_opnames_list ON stock_opnames (created_at DESC);
CREATE INDEX idx_stock_opnames_posted_date ON stock_opnames (business_date) WHERE status = 'posted';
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
    source_branch_id    uuid        NOT NULL REFERENCES branches (id),
    dest_branch_id      uuid        NOT NULL REFERENCES branches (id),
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
CREATE FUNCTION stock_transfers_branch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT branch_id INTO NEW.source_branch_id FROM warehouses WHERE id = NEW.source_warehouse_id;
    SELECT branch_id INTO NEW.dest_branch_id FROM warehouses WHERE id = NEW.dest_warehouse_id;
    RETURN NEW;
END $$;
CREATE TRIGGER trg_stock_transfers_branch BEFORE INSERT OR UPDATE OF source_warehouse_id, dest_warehouse_id ON stock_transfers
    FOR EACH ROW EXECUTE FUNCTION stock_transfers_branch();
CREATE INDEX idx_stock_transfers_source ON stock_transfers (source_branch_id, created_at DESC);
CREATE INDEX idx_stock_transfers_dest ON stock_transfers (dest_branch_id, created_at DESC);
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
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS stock_transfer_lines;
DROP TABLE IF EXISTS stock_transfers;
DROP FUNCTION IF EXISTS stock_transfers_branch();
DROP TABLE IF EXISTS stock_opname_lines;
DROP TABLE IF EXISTS stock_opnames;
DROP TABLE IF EXISTS stock_adjustment_lines;
DROP TABLE IF EXISTS stock_adjustments;
`)
		},
	}
}
