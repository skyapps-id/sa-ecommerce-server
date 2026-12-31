package migration

import "database/sql"

// ledgerStockTransfersMigration books goods sent to another branch: they change
// no value, but whose stock it is (RFC 0017 §4, RFC 0027 §7).
func ledgerStockTransfersMigration() Migration {
	return Migration{
		Version:     "2027010101",
		Description: "write journals for stock transfers between branches",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TRIGGER ledger_enqueue AFTER INSERT OR UPDATE OF status ON stock_transfers
    FOR EACH ROW WHEN (NEW.source_branch_id <> NEW.dest_branch_id)
    EXECUTE FUNCTION ledger_enqueue_status('stock_transfer', 'posted');

-- Those posted since bookkeeping started have no journal yet. Ones in a closed
-- month are booked on the first open day.
INSERT INTO ledger_queue (source, source_id)
SELECT 'stock_transfer', t.id FROM stock_transfers t JOIN ledger_state s ON s.started_at IS NOT NULL
WHERE t.status = 'posted' AND t.source_branch_id <> t.dest_branch_id AND t.business_date >= s.start_date
ORDER BY t.business_date, t.id;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TRIGGER IF EXISTS ledger_enqueue ON stock_transfers;
DELETE FROM ledger_queue WHERE source = 'stock_transfer';
`)
		},
	}
}
