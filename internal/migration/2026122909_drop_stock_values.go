package migration

import "database/sql"

// dropStockValuesMigration drops the stock value per scope: the stock list no
// longer shows a total, so a stock move no longer keeps one. The stock value
// report sums stock_variant_totals when it is opened.
//
// It also indexes orders and products by creation time alone: their lists are
// newest first, and with several statuses chosen (or none) the index that
// starts with the status cannot return them in order.
func dropStockValuesMigration() Migration {
	return Migration{
		Version:     "2026122909",
		Description: "drop stock values, index orders and products by creation",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
LOCK TABLE stock_balances, stock_variant_totals IN SHARE ROW EXCLUSIVE MODE;
`+dropStockValueCounters+`
-- Recount everything from stock_balances.
CREATE FUNCTION stock_counters_rebuild() RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    LOCK TABLE stock_balances, product_variants IN SHARE ROW EXCLUSIVE MODE;
    DELETE FROM stock_variant_totals;
    INSERT INTO stock_variant_totals (variant_id, scope_id, on_hand, reserved, value)
    SELECT b.variant_id, s.scope_id, sum(b.qty_on_hand), sum(b.qty_reserved), sum(b.qty_on_hand * b.avg_cost)
    FROM stock_balances b
    CROSS JOIN LATERAL (VALUES (b.warehouse_id), ('00000000-0000-0000-0000-000000000000'::uuid)) s (scope_id)
    GROUP BY b.variant_id, s.scope_id;
END $$;

CREATE INDEX idx_orders_created ON orders (created_at DESC, id DESC);
CREATE INDEX idx_products_created ON products (created_at DESC, id DESC);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
LOCK TABLE stock_balances, stock_variant_totals IN SHARE ROW EXCLUSIVE MODE;
DROP INDEX idx_products_created;
DROP INDEX idx_orders_created;
DROP FUNCTION stock_counters_rebuild();
`+stockValueCounters+`
SELECT stock_counters_rebuild();
`)
		},
	}
}

const dropStockValueCounters = `
DROP TRIGGER trg_stock_variant_totals_count_ins ON stock_variant_totals;
DROP TRIGGER trg_stock_variant_totals_count_upd ON stock_variant_totals;
DROP TRIGGER trg_stock_variant_totals_count_del ON stock_variant_totals;
DROP FUNCTION stock_totals_count();
DROP FUNCTION stock_counters_rebuild();
DROP TABLE stock_values;
`
