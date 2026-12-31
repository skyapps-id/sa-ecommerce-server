package migration

import "database/sql"

// countersMigration keeps list counts in tables of their own, maintained by
// triggers, so the admin lists never count whole tables on a request:
//
//   - stock_variant_totals: stock per variant and warehouse, plus a row for its
//     branch and one for every warehouse together (scope = the nil uuid), fed by
//     stock_balances. A warehouse with stock never changes branch.
//   - order_status_counts: orders per branch and status, and those needing a refund,
//     split over 16 shards picked from the order's id, so concurrent orders do
//     not queue on one hot row; readers sum the shards.
//
// stock_counters_rebuild() and order_counters_rebuild() recount from scratch,
// should a counter ever need repair.
func countersMigration() Migration {
	return Migration{
		Version:     "2026122905",
		Description: "create trigger-maintained list counters",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE FUNCTION counter_shard(id uuid) RETURNS smallint
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$ SELECT (hashtext(id::text) & 15)::smallint $$;

-- Minimum stock of products that set none (entity.LowStockThreshold).
CREATE FUNCTION stock_low_threshold() RETURNS numeric
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$ SELECT 5::numeric $$;

-- Triggers fire once per statement and read its transition tables, so a bulk
-- write costs one upsert per touched counter row, not one per written row.
-- Upserts go in key order so concurrent statements lock rows in the same order.

-- transition_rows names the statement's changed rows with a sign: +1 for new
-- rows, -1 for old ones (an update has both). Transition tables exist only for
-- their own event, so each statement's query is built for it.
CREATE FUNCTION transition_rows(op text, cols text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE op
        WHEN 'INSERT' THEN format('SELECT 1 AS sign, %s FROM new_rows', cols)
        WHEN 'DELETE' THEN format('SELECT -1 AS sign, %s FROM old_rows', cols)
        ELSE format('SELECT 1 AS sign, %1$s FROM new_rows UNION ALL SELECT -1, %1$s FROM old_rows', cols)
    END
$$;

-- Stock per variant and scope -------------------------------------------------

CREATE TABLE stock_variant_totals (
    variant_id uuid          NOT NULL REFERENCES product_variants (id) ON DELETE CASCADE,
    scope_id   uuid          NOT NULL,
    on_hand    numeric(16,3) NOT NULL DEFAULT 0,
    reserved   numeric(16,3) NOT NULL DEFAULT 0,
    value      numeric       NOT NULL DEFAULT 0,
    PRIMARY KEY (variant_id, scope_id)
);
CREATE INDEX idx_stock_variant_totals_scope ON stock_variant_totals (scope_id, variant_id);

-- stock_balances → stock_variant_totals, for the cell's warehouse, its branch and all.
CREATE FUNCTION stock_balances_count() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format($q$
    INSERT INTO stock_variant_totals AS t (variant_id, scope_id, on_hand, reserved, value)
    SELECT d.variant_id, sc.scope_id, sum(d.sign * d.qty_on_hand), sum(d.sign * d.qty_reserved),
           sum(d.sign * d.qty_on_hand * d.avg_cost)
    FROM (%s) d
    JOIN warehouses w ON w.id = d.warehouse_id
    CROSS JOIN LATERAL (VALUES (d.warehouse_id), (w.branch_id), ('00000000-0000-0000-0000-000000000000'::uuid)) sc (scope_id)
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

-- Recount everything from stock_balances.
CREATE FUNCTION stock_counters_rebuild() RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    LOCK TABLE stock_balances, product_variants IN SHARE ROW EXCLUSIVE MODE;
    DELETE FROM stock_variant_totals;
    INSERT INTO stock_variant_totals (variant_id, scope_id, on_hand, reserved, value)
    SELECT b.variant_id, s.scope_id, sum(b.qty_on_hand), sum(b.qty_reserved), sum(b.qty_on_hand * b.avg_cost)
    FROM stock_balances b
    JOIN warehouses w ON w.id = b.warehouse_id
    CROSS JOIN LATERAL (VALUES (b.warehouse_id), (w.branch_id), ('00000000-0000-0000-0000-000000000000'::uuid)) s (scope_id)
    GROUP BY b.variant_id, s.scope_id;
END $$;

-- Orders per status ------------------------------------------------------------

CREATE TABLE order_status_counts (
    branch_id uuid     NOT NULL REFERENCES branches (id) ON DELETE CASCADE,
    status    text     NOT NULL,
    shard     smallint NOT NULL,
    n         bigint   NOT NULL DEFAULT 0,
    refund    bigint   NOT NULL DEFAULT 0,
    PRIMARY KEY (branch_id, status, shard)
);

CREATE FUNCTION orders_count() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    src text := transition_rows(TG_OP, 'id, branch_id, status, needs_refund');
BEGIN
    IF TG_OP = 'UPDATE' THEN
        -- Only orders whose status or refund flag changed.
        src := $s$
        SELECT x.* FROM new_rows nr JOIN old_rows orow USING (id)
        CROSS JOIN LATERAL (VALUES (1, nr.id, nr.branch_id, nr.status, nr.needs_refund),
                                   (-1, orow.id, orow.branch_id, orow.status, orow.needs_refund)) x (sign, id, branch_id, status, needs_refund)
        WHERE nr.status <> orow.status OR nr.needs_refund <> orow.needs_refund
        $s$;
    END IF;
    EXECUTE format($q$
    INSERT INTO order_status_counts AS c (branch_id, status, shard, n, refund)
    SELECT branch_id, status, shard, n, r FROM (
        SELECT branch_id, status, counter_shard(id) AS shard, sum(sign) AS n, sum(sign * needs_refund::int) AS r
        FROM (%s) d GROUP BY 1, 2, 3
    ) x
    WHERE n <> 0 OR r <> 0
    ORDER BY 1, 2, 3
    ON CONFLICT (branch_id, status, shard) DO UPDATE SET n = c.n + EXCLUDED.n, refund = c.refund + EXCLUDED.refund
    $q$, src);
    RETURN NULL;
END $$;

CREATE TRIGGER trg_orders_count_ins AFTER INSERT ON orders
    REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION orders_count();
CREATE TRIGGER trg_orders_count_upd AFTER UPDATE ON orders
    REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION orders_count();
CREATE TRIGGER trg_orders_count_del AFTER DELETE ON orders
    REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION orders_count();

CREATE FUNCTION order_counters_rebuild() RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    LOCK TABLE orders IN SHARE ROW EXCLUSIVE MODE;
    DELETE FROM order_status_counts;
    INSERT INTO order_status_counts (branch_id, status, shard, n, refund)
    SELECT branch_id, status, counter_shard(id), count(*), count(*) FILTER (WHERE needs_refund)
    FROM orders GROUP BY 1, 2, 3;
END $$;

-- Count what is there already (after a rollback on a database with data).
SELECT stock_counters_rebuild();
SELECT order_counters_rebuild();
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TRIGGER IF EXISTS trg_orders_count_ins ON orders;
DROP TRIGGER IF EXISTS trg_orders_count_upd ON orders;
DROP TRIGGER IF EXISTS trg_orders_count_del ON orders;
DROP TRIGGER IF EXISTS trg_stock_balances_count_ins ON stock_balances;
DROP TRIGGER IF EXISTS trg_stock_balances_count_upd ON stock_balances;
DROP TRIGGER IF EXISTS trg_stock_balances_count_del ON stock_balances;
DROP FUNCTION IF EXISTS order_counters_rebuild();
DROP FUNCTION IF EXISTS orders_count();
DROP TABLE IF EXISTS order_status_counts;
DROP FUNCTION IF EXISTS stock_counters_rebuild();
DROP FUNCTION IF EXISTS stock_balances_count();
DROP TABLE IF EXISTS stock_variant_totals;
DROP FUNCTION IF EXISTS transition_rows(text, text);
DROP FUNCTION IF EXISTS stock_low_threshold();
DROP FUNCTION IF EXISTS counter_shard(uuid);
`)
		},
	}
}
