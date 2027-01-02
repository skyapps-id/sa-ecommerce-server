// Package maintenance empties the store's tables (RFC 0025 §3).
package maintenance

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
)

var _ repository.MaintenanceRepository = (*Repository)(nil)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Tables(ctx context.Context) ([]string, error) {
	var out []string
	return out, r.db.WithContext(ctx).Raw("SELECT tablename FROM pg_tables WHERE schemaname = 'public' ORDER BY tablename").
		Scan(&out).Error
}

// Preview counts whole tables: it runs only when the Owner opens the dialog.
func (r *Repository) Preview(ctx context.Context) (*entity.PurgePreview, error) {
	db := r.db.WithContext(ctx)
	out := &entity.PurgePreview{}
	if err := db.Raw(`
SELECT 'orders' AS key, (SELECT COALESCE(sum(n), 0)::bigint FROM order_status_counts) AS rows
UNION ALL SELECT 'purchases', count(*) FROM purchases
UNION ALL SELECT 'stock_documents', (SELECT count(*) FROM stock_adjustments) + (SELECT count(*) FROM stock_opnames)
                                  + (SELECT count(*) FROM stock_transfers)
UNION ALL SELECT 'stock_movements', count(*) FROM stock_movements
UNION ALL SELECT 'cash_entries', count(*) FROM cash_account_entries
UNION ALL SELECT 'journals', count(*) FROM ledger_journals
UNION ALL SELECT 'delivery_trips', count(*) FROM delivery_trips
UNION ALL SELECT 'reviews', count(*) FROM product_reviews
UNION ALL SELECT 'products', count(*) FROM products
UNION ALL SELECT 'customers', count(*) FROM customers
UNION ALL SELECT 'suppliers', count(*) FROM suppliers
UNION ALL SELECT 'promotions', (SELECT count(*) FROM promotions) + (SELECT count(*) FROM flash_sales)`).Scan(&out.Counts).Error; err != nil {
		return nil, err
	}
	var s struct {
		OpenOrders                    int64
		Payable, Clearing, StockValue decimal.Decimal
		StockCells                    int64
		Bookkeeping                   bool
	}
	if err := db.Raw(`
SELECT (SELECT COALESCE(sum(n), 0)::bigint FROM order_status_counts
        WHERE status IN ('PAID', 'CONFIRMED', 'PROCESSING', 'SHIPPED', 'DELIVERED')) AS open_orders,
       (SELECT COALESCE(sum(total_amount - paid_amount), 0) FROM purchases WHERE status = 'posted') AS payable,
       (SELECT COALESCE(sum(amount), 0) FROM payments WHERE requires_clearing AND clearing_settlement_id IS NULL) AS clearing,
       (SELECT count(*) FROM stock_balances WHERE qty_on_hand > 0) AS stock_cells,
       (SELECT COALESCE(round(sum(qty_on_hand * avg_cost), 2), 0) FROM stock_balances) AS stock_value,
       (SELECT started_at IS NOT NULL FROM ledger_state) AS bookkeeping`).Scan(&s).Error; err != nil {
		return nil, err
	}
	out.OpenOrders, out.Payable, out.Clearing = s.OpenOrders, s.Payable, s.Clearing
	out.StockCells, out.StockValue, out.Bookkeeping = s.StockCells, s.StockValue, s.Bookkeeping
	return out, db.Raw("SELECT name, balance FROM cash_accounts WHERE balance <> 0 ORDER BY is_system DESC, code").Scan(&out.Cash).Error
}

// lockFor bounds the wait: everybody else waits behind this lock.
const lockFor = "10s"

func (r *Repository) Lock(ctx context.Context, tx *gorm.DB, tables []string) (bool, error) {
	db := tx.WithContext(ctx)
	if err := db.Exec("SET LOCAL lock_timeout = '" + lockFor + "'").Error; err != nil {
		return false, err
	}
	// EXCLUSIVE lets readers in, pg_dump too.
	err := db.Exec("LOCK TABLE " + list(tables) + " IN EXCLUSIVE MODE").Error
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "55P03" || pg.Code == "40P01") { // lock_not_available, deadlock_detected
		return false, nil
	}
	return err == nil, err
}

// StockCells are the FIFO layers left of products that use them, and the rest
// at its average cost.
func (r *Repository) StockCells(ctx context.Context, tx *gorm.DB) ([]entity.StockCell, error) {
	var out []entity.StockCell
	return out, tx.WithContext(ctx).Raw(`
WITH layers AS (
    SELECT l.warehouse_id, l.variant_id, l.batch_id, l.qty_remaining AS qty, l.unit_cost, l.received_at, l.id
    FROM stock_cost_layers l
    JOIN product_variants v ON v.id = l.variant_id
    JOIN products p ON p.id = v.product_id AND p.cost_method = 'fifo'
    WHERE l.qty_remaining > 0
), cells AS (
    SELECT warehouse_id, variant_id, batch_id, qty, unit_cost, received_at, id FROM layers
    UNION ALL
    SELECT b.warehouse_id, b.variant_id, b.batch_id, b.qty_on_hand - COALESCE(s.qty, 0), b.avg_cost, NULL, NULL
    FROM stock_balances b
    LEFT JOIN LATERAL (SELECT sum(l.qty) AS qty FROM layers l
        WHERE l.warehouse_id = b.warehouse_id AND l.variant_id = b.variant_id
          AND l.batch_id IS NOT DISTINCT FROM b.batch_id) s ON true
    WHERE b.qty_on_hand > COALESCE(s.qty, 0)
)
SELECT c.warehouse_id, c.variant_id, c.batch_id, v.uom_id AS unit_id, c.qty, c.unit_cost
FROM cells c JOIN product_variants v ON v.id = c.variant_id
ORDER BY c.warehouse_id, c.variant_id, c.batch_id, c.received_at NULLS LAST, c.id`).Scan(&out).Error
}

func (r *Repository) CashBalances(ctx context.Context, tx *gorm.DB) (map[string]decimal.Decimal, error) {
	var rows []struct {
		ID      string
		Balance decimal.Decimal
	}
	if err := tx.WithContext(ctx).Raw("SELECT id, balance FROM cash_accounts WHERE balance <> 0").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]decimal.Decimal, len(rows))
	for _, a := range rows {
		out[a.ID] = a.Balance
	}
	return out, nil
}

// Truncate names every table, without CASCADE: a table that points at one of
// these and is not among them makes it fail instead of being emptied too.
func (r *Repository) Truncate(ctx context.Context, tx *gorm.DB, tables []string) error {
	return tx.WithContext(ctx).Exec("TRUNCATE " + list(tables)).Error
}

func (r *Repository) StartOver(ctx context.Context, tx *gorm.DB, resetNumbers bool, day time.Time) error {
	db := tx.WithContext(ctx)
	for _, q := range []string{
		"UPDATE cash_accounts SET balance = 0 WHERE balance <> 0",
		"UPDATE promotions SET used = 0, discount_total = 0 WHERE used <> 0 OR discount_total <> 0",
		"UPDATE promotion_vouchers SET used = 0 WHERE used <> 0",
		"UPDATE flash_sale_items SET sold = 0 WHERE sold <> 0",
		// Orders already on their way were sold before: they do not come again.
		"UPDATE marketplace_shops SET connected_at = now(), wallet_synced_at = NULL",
	} {
		if err := db.Exec(q).Error; err != nil {
			return err
		}
	}
	if resetNumbers {
		// Suppliers stay, and so do the codes they have.
		if err := db.Exec("DELETE FROM document_sequences WHERE doc_type <> 'SUPPLIER'").Error; err != nil {
			return err
		}
	}
	return db.Exec(`UPDATE ledger_state SET start_date = CASE WHEN started_at IS NULL THEN start_date ELSE CAST(? AS date) END,
		started_at = NULL, closed_through = NULL`, day.Format("2006-01-02")).Error
}

func (r *Repository) DropEmptyBatches(ctx context.Context, tx *gorm.DB) error {
	return tx.WithContext(ctx).Exec(`DELETE FROM stock_batches b
		WHERE NOT EXISTS (SELECT 1 FROM stock_balances s WHERE s.batch_id = b.id)`).Error
}

// builtIn is true for a row that a migration put there: both have the time of
// the same transaction.
const builtIn = "created_at IN (SELECT applied_at FROM migrations)"

const headOffice = "(SELECT id FROM branches WHERE is_hq)"

func (r *Repository) KeepBuiltIn(ctx context.Context, tx *gorm.DB, sessionID string) error {
	db := tx.WithContext(ctx)
	for _, q := range []string{
		"DELETE FROM document_sequences",
		"DELETE FROM units_of_measure WHERE NOT is_system",
		"DELETE FROM warehouses WHERE NOT is_system",
		"UPDATE warehouses SET is_active = true, is_online = true, branch_id = " + headOffice,
		"DELETE FROM cash_accounts WHERE NOT is_system OR branch_id <> " + headOffice,
		"UPDATE cash_accounts SET balance = 0, is_active = true, branch_id = " + headOffice,
		"DELETE FROM expense_categories WHERE system_key IS NULL AND NOT " + builtIn,
		`DELETE FROM ledger_links l WHERE NOT EXISTS (SELECT 1 FROM cash_accounts c WHERE c.id = l.ref_id)
		    AND NOT EXISTS (SELECT 1 FROM expense_categories c WHERE c.id = l.ref_id)`,
		`DELETE FROM ledger_accounts a WHERE system_key IS NULL AND NOT ` + builtIn + `
		    AND NOT EXISTS (SELECT 1 FROM ledger_links l WHERE l.account_id = a.id)`,
		"UPDATE ledger_state SET start_date = NULL, started_at = NULL, closed_through = NULL",
		"UPDATE ledger_fiscal_year SET start_month = 1",
	} {
		if err := db.Exec(q).Error; err != nil {
			return err
		}
	}
	// The log takes no deletes from the program; starting from nothing is the
	// one exception, and the backup made just before has it.
	for _, q := range []string{
		"ALTER TABLE audit_logs DISABLE TRIGGER trg_audit_logs_append_only",
		"TRUNCATE audit_logs",
		"ALTER TABLE audit_logs ENABLE TRIGGER trg_audit_logs_append_only",
		`DELETE FROM admins a WHERE NOT EXISTS (SELECT 1 FROM admin_roles x JOIN roles r ON r.id = x.role_id
		    WHERE x.admin_id = a.id AND r.code = 'owner')`,
		"DELETE FROM roles WHERE code IS NULL",
		"DELETE FROM branches WHERE NOT is_hq",
		"UPDATE branches SET code = 'PUSAT', name = 'Pusat', city = '', phone = ''",
	} {
		if err := db.Exec(q).Error; err != nil {
			return err
		}
	}
	return db.Exec("DELETE FROM sessions WHERE CAST(id AS text) <> ?", sessionID).Error
}

// list quotes table names; they come from the code or the catalog, never from a request.
func list(tables []string) string {
	q := make([]string, len(tables))
	for i, t := range tables {
		q[i] = `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
	}
	return strings.Join(q, ", ")
}
