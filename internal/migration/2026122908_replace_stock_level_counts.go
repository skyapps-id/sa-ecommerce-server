package migration

import "database/sql"

// stockValuesMigration drops the per-level variant counts, which the stock
// list no longer shows. What stays:
//
//   - stock_variant_totals: stock per variant and warehouse, plus a row for
//     every warehouse together, without its copy of the minimum stock.
//   - stock_values: the stock value per scope, in 16 shards.
//
// Holding or releasing stock for an order now writes no counter, as it does
// not change the value.
func stockValuesMigration() Migration {
	return Migration{
		Version:     "2026122908",
		Description: "replace stock level counts with stock values",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
LOCK TABLE stock_balances, product_variants, products IN SHARE ROW EXCLUSIVE MODE;
`+dropStockCounters+`
DROP TABLE stock_level_counts;

CREATE TABLE stock_variant_totals (
    variant_id uuid          NOT NULL REFERENCES product_variants (id) ON DELETE CASCADE,
    scope_id   uuid          NOT NULL,
    on_hand    numeric(16,3) NOT NULL DEFAULT 0,
    reserved   numeric(16,3) NOT NULL DEFAULT 0,
    value      numeric       NOT NULL DEFAULT 0,
    PRIMARY KEY (variant_id, scope_id)
);
CREATE INDEX idx_stock_variant_totals_scope ON stock_variant_totals (scope_id, variant_id);

-- stock_balances → stock_variant_totals, for the cell's warehouse and for all.
CREATE FUNCTION stock_balances_count() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format($q$
    INSERT INTO stock_variant_totals AS t (variant_id, scope_id, on_hand, reserved, value)
    SELECT d.variant_id, sc.scope_id, sum(d.sign * d.qty_on_hand), sum(d.sign * d.qty_reserved),
           sum(d.sign * d.qty_on_hand * d.avg_cost)
    FROM (%s) d
    CROSS JOIN LATERAL (VALUES (d.warehouse_id), ('00000000-0000-0000-0000-000000000000'::uuid)) sc (scope_id)
    JOIN product_variants v ON v.id = d.variant_id -- a variant being deleted takes its totals with it
    GROUP BY d.variant_id, sc.scope_id
    HAVING sum(d.sign * d.qty_on_hand) <> 0 OR sum(d.sign * d.qty_reserved) <> 0
        OR sum(d.sign * d.qty_on_hand * d.avg_cost) <> 0
    ORDER BY d.variant_id, sc.scope_id
    ON CONFLICT (variant_id, scope_id) DO UPDATE
        SET on_hand = t.on_hand + EXCLUDED.on_hand,
            reserved = t.reserved + EXCLUDED.reserved,
            value = t.value + EXCLUDED.value
    $q$, transition_rows(TG_OP, 'variant_id, warehouse_id, qty_on_hand, qty_reserved, avg_cost'));
    RETURN NULL;
END $$;

CREATE TRIGGER trg_stock_balances_count_ins AFTER INSERT ON stock_balances
    REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION stock_balances_count();
CREATE TRIGGER trg_stock_balances_count_upd AFTER UPDATE ON stock_balances
    REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION stock_balances_count();
CREATE TRIGGER trg_stock_balances_count_del AFTER DELETE ON stock_balances
    REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION stock_balances_count();
`+stockValueCounters+`
SELECT stock_counters_rebuild();
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
LOCK TABLE stock_balances, product_variants, products IN SHARE ROW EXCLUSIVE MODE;
`+dropStockCounters+`
DROP TABLE stock_values;
`+stockCounterTables+stockCounterTriggers+`
SELECT stock_counters_rebuild();
`)
		},
	}
}

// dropStockCounters drops everything both versions of the counters share.
const dropStockCounters = `
DROP TRIGGER IF EXISTS trg_product_variants_count_ins ON product_variants;
DROP TRIGGER IF EXISTS trg_product_variants_count_del ON product_variants;
DROP TRIGGER IF EXISTS trg_products_min_stock_count ON products;
DROP TRIGGER trg_stock_balances_count_ins ON stock_balances;
DROP TRIGGER trg_stock_balances_count_upd ON stock_balances;
DROP TRIGGER trg_stock_balances_count_del ON stock_balances;
DROP FUNCTION stock_counters_rebuild();
DROP FUNCTION IF EXISTS product_variants_count();
DROP FUNCTION IF EXISTS products_min_stock_count();
DROP TABLE stock_variant_totals;
DROP FUNCTION stock_totals_count();
DROP FUNCTION stock_balances_count();
`

// stockValueCounters sums the stock value per scope; 2026122909 dropped it.
const stockValueCounters = `
CREATE TABLE stock_values (
    scope_id uuid     NOT NULL,
    shard    smallint NOT NULL,
    value    numeric  NOT NULL DEFAULT 0,
    PRIMARY KEY (scope_id, shard)
);

-- stock_variant_totals → stock_values.
CREATE FUNCTION stock_totals_count() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format($q$
    INSERT INTO stock_values AS c (scope_id, shard, value)
    SELECT scope_id, counter_shard(variant_id), sum(sign * value) FROM (%s) d
    GROUP BY 1, 2
    HAVING sum(sign * value) <> 0
    ORDER BY 1, 2
    ON CONFLICT (scope_id, shard) DO UPDATE SET value = c.value + EXCLUDED.value
    $q$, transition_rows(TG_OP, 'scope_id, variant_id, value'));
    RETURN NULL;
END $$;

CREATE TRIGGER trg_stock_variant_totals_count_ins AFTER INSERT ON stock_variant_totals
    REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION stock_totals_count();
CREATE TRIGGER trg_stock_variant_totals_count_upd AFTER UPDATE ON stock_variant_totals
    REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION stock_totals_count();
CREATE TRIGGER trg_stock_variant_totals_count_del AFTER DELETE ON stock_variant_totals
    REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION stock_totals_count();

-- Recount everything from stock_balances (also the backfill).
CREATE FUNCTION stock_counters_rebuild() RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    LOCK TABLE stock_balances, product_variants IN SHARE ROW EXCLUSIVE MODE;
    ALTER TABLE stock_variant_totals DISABLE TRIGGER USER;
    DELETE FROM stock_variant_totals;
    INSERT INTO stock_variant_totals (variant_id, scope_id, on_hand, reserved, value)
    SELECT b.variant_id, s.scope_id, sum(b.qty_on_hand), sum(b.qty_reserved), sum(b.qty_on_hand * b.avg_cost)
    FROM stock_balances b
    CROSS JOIN LATERAL (VALUES (b.warehouse_id), ('00000000-0000-0000-0000-000000000000'::uuid)) s (scope_id)
    GROUP BY b.variant_id, s.scope_id;
    ALTER TABLE stock_variant_totals ENABLE TRIGGER USER;

    DELETE FROM stock_values;
    INSERT INTO stock_values (scope_id, shard, value)
    SELECT scope_id, counter_shard(variant_id), sum(value) FROM stock_variant_totals GROUP BY 1, 2;
END $$;
`
