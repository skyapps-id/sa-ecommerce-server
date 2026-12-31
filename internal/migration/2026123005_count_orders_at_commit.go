package migration

import "database/sql"

// ordersCountMigration counts orders when a transaction commits, not while it
// still works. The counters are shared by every order: held during a checkout
// or a payment they made the two wait for each other (RFC 0010 §4).
func ordersCountMigration() Migration {
	return Migration{
		Version:     "2026123005",
		Description: "count orders per status when a transaction commits",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TRIGGER trg_orders_count_ins ON orders;
DROP TRIGGER trg_orders_count_upd ON orders;
DROP TRIGGER trg_orders_count_del ON orders;
DROP FUNCTION orders_count();

CREATE FUNCTION orders_count_add(id uuid, branch uuid, status text, n int, refund int) RETURNS void LANGUAGE sql AS $$
    INSERT INTO order_status_counts AS c (branch_id, status, shard, n, refund) VALUES ($2, $3, counter_shard($1), $4, $5)
    ON CONFLICT (branch_id, status, shard) DO UPDATE SET n = c.n + EXCLUDED.n, refund = c.refund + EXCLUDED.refund
$$;

-- The status left before the one entered. Orders only move forward, so
-- transactions meet at the counters in one order.
CREATE FUNCTION orders_count() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.status = NEW.status THEN
        IF OLD.needs_refund <> NEW.needs_refund THEN
            PERFORM orders_count_add(NEW.id, NEW.branch_id, NEW.status, 0, NEW.needs_refund::int - OLD.needs_refund::int);
        END IF;
        RETURN NULL;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        PERFORM orders_count_add(OLD.id, OLD.branch_id, OLD.status, -1, -OLD.needs_refund::int);
    END IF;
    IF TG_OP <> 'DELETE' THEN
        PERFORM orders_count_add(NEW.id, NEW.branch_id, NEW.status, 1, NEW.needs_refund::int);
    END IF;
    RETURN NULL;
END $$;

CREATE CONSTRAINT TRIGGER trg_orders_count AFTER INSERT OR DELETE OR UPDATE OF status, needs_refund ON orders
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION orders_count();
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TRIGGER trg_orders_count ON orders;
DROP FUNCTION orders_count();
DROP FUNCTION orders_count_add(uuid, uuid, text, int, int);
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
`)
		},
	}
}
