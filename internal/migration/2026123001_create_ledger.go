package migration

import "database/sql"

// ledgerMigration is the general ledger of RFC 0017. Journals are append-only
// and balanced by the database itself, and triggers keep one total per account,
// day and branch, so no report ever sums the lines.
//
// Documents reach the ledger through ledger_queue: triggers on the document
// tables add a row in the document's own transaction, and a worker writes the
// journal afterwards. A shopper's payment never waits for bookkeeping, and
// nothing committed is ever missed.
func ledgerMigration() Migration {
	return Migration{
		Version:     "2026123001",
		Description: "create the chart of accounts and general ledger",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE ledger_accounts (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    code       text        NOT NULL UNIQUE CHECK (code <> ''),
    name       text        NOT NULL CHECK (name <> ''),
    name_en    text        NOT NULL DEFAULT '',
    type       text        NOT NULL CHECK (type IN ('cash_bank', 'receivable', 'inventory', 'other_asset', 'fixed_asset',
                                                    'payable', 'other_liability', 'long_term_liability', 'equity',
                                                    'income', 'cogs', 'expense', 'other_income', 'other_expense')),
    -- What the automatic journals look the account up by.
    system_key text        UNIQUE,
    is_active  boolean     NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Codes and names follow SA-ERP's chart. Cash & bank accounts get 1-1101 and up,
-- expense categories 6-2001 and up, when the worker first sees them.
INSERT INTO ledger_accounts (code, name, name_en, type, system_key) VALUES
    ('1-1201', 'Piutang Payment Gateway',            'Payment Gateway Receivable',        'receivable',          'clearing'),
    ('1-1301', 'Persediaan Barang',                  'Merchandise Inventory',             'inventory',           'inventory'),
    ('1-1302', 'Barang Terjual Dalam Proses',        'Sold Goods in Progress',            'inventory',           'goods_in_progress'),
    ('1-1401', 'Uang Muka Pembelian',                'Purchase Advances',                 'other_asset',         NULL),
    ('1-1402', 'PPN Masukan',                        'Input VAT',                         'other_asset',         'input_vat'),
    ('1-1403', 'Beban Dibayar di Muka',              'Prepaid Expenses',                  'other_asset',         NULL),
    ('1-1501', 'Peralatan',                          'Equipment',                         'fixed_asset',         NULL),
    ('1-1502', 'Kendaraan',                          'Vehicles',                          'fixed_asset',         NULL),
    ('1-1509', 'Akumulasi Penyusutan',               'Accumulated Depreciation',          'fixed_asset',         NULL),
    ('2-1101', 'Hutang Dagang',                      'Trade Payables',                    'payable',             'payable'),
    ('2-1201', 'PPN Keluaran',                       'Output VAT',                        'other_liability',     'output_vat'),
    ('2-1202', 'PPh Terutang',                       'Income Tax Payable',                'other_liability',     NULL),
    ('2-1301', 'Uang Muka Pelanggan',                'Customer Deposits',                 'other_liability',     'customer_deposits'),
    ('2-1401', 'Pinjaman Bank',                      'Bank Loans',                        'long_term_liability', NULL),
    ('3-1001', 'Modal Pemilik',                      'Owner''s Capital',                  'equity',              'capital'),
    ('3-1005', 'Ekuitas Saldo Awal',                 'Opening Balance Equity',            'equity',              'opening_equity'),
    ('3-1101', 'Prive Pemilik',                      'Owner''s Drawings',                 'equity',              'owner_draw'),
    ('4-1001', 'Penjualan Produk',                   'Product Sales',                     'income',              'sales'),
    ('4-1101', 'Pendapatan Ongkir',                  'Shipping Income',                   'income',              'shipping_income'),
    ('4-1201', 'Potongan Penjualan',                 'Sales Discounts',                   'income',              'sales_discount'),
    ('5-1001', 'HPP Produk',                         'Product COGS',                      'cogs',                'cogs'),
    ('5-1002', 'Selisih Pembelian & Retur',          'Purchase and Return Differences',   'cogs',                'purchase_difference'),
    ('6-1006', 'Beban Penyusutan',                   'Depreciation Expense',              'expense',             NULL),
    ('6-1008', 'Selisih Persediaan (Kurang)',        'Inventory Loss',                    'expense',             'inventory_loss'),
    ('6-1009', 'Penghapusan Persediaan',             'Inventory Write-off',               'expense',             'inventory_write_off'),
    ('6-1010', 'Selisih Kas',                        'Cash Short/Over',                   'expense',             'cash_difference'),
    ('7-1001', 'Pendapatan Lain-lain',               'Other Income',                      'other_income',        'other_income'),
    ('7-1002', 'Selisih Persediaan (Surplus)',       'Inventory Gain',                    'other_income',        'inventory_gain'),
    ('8-1001', 'Beban Bunga',                        'Interest Expense',                  'other_expense',       NULL);

-- The account of every cash & bank account and expense category; the worker
-- adds one for each new one.
CREATE TABLE ledger_links (
    kind       text NOT NULL CHECK (kind IN ('cash_account', 'expense_category')),
    ref_id     uuid NOT NULL,
    account_id uuid NOT NULL REFERENCES ledger_accounts (id),
    PRIMARY KEY (kind, ref_id)
);
CREATE INDEX idx_ledger_links_account ON ledger_links (account_id);

-- One row. Its lock puts every writer of the ledger in line.
CREATE TABLE ledger_state (
    only_row       boolean     PRIMARY KEY DEFAULT true CHECK (only_row),
    start_date     date,
    started_at     timestamptz,
    closed_through date,
    CHECK (started_at IS NULL OR start_date IS NOT NULL),
    CHECK (closed_through IS NULL OR started_at IS NOT NULL)
);
INSERT INTO ledger_state DEFAULT VALUES;

CREATE TABLE ledger_journals (
    id            uuid          PRIMARY KEY,
    -- Set by the manual journal form, so a resend posts once.
    client_id     text          UNIQUE,
    number        text          NOT NULL UNIQUE CHECK (number <> ''),
    entry_date    date          NOT NULL,
    source        text          NOT NULL,
    source_id     uuid,
    source_number text          NOT NULL DEFAULT '',
    is_void       boolean       NOT NULL DEFAULT false,
    description   text          NOT NULL DEFAULT '',
    total         numeric(18,2) NOT NULL CHECK (total > 0),
    reverses_id   uuid          UNIQUE REFERENCES ledger_journals (id),
    created_by    uuid          REFERENCES admins (id),
    created_at    timestamptz   NOT NULL DEFAULT now()
);
CREATE INDEX idx_ledger_journals_date ON ledger_journals (entry_date DESC, number DESC);
CREATE INDEX idx_ledger_journals_source ON ledger_journals (source, source_id);

CREATE TABLE ledger_lines (
    id         bigint        GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    journal_id uuid          NOT NULL REFERENCES ledger_journals (id),
    account_id uuid          NOT NULL REFERENCES ledger_accounts (id),
    entry_date date          NOT NULL,
    debit      numeric(18,2) NOT NULL DEFAULT 0 CHECK (debit >= 0),
    credit     numeric(18,2) NOT NULL DEFAULT 0 CHECK (credit >= 0),
    memo       text          NOT NULL DEFAULT '',
    -- NULL is the company itself (RFC 0027 §7).
    branch_id  uuid          REFERENCES branches (id),
    CHECK ((debit > 0) <> (credit > 0))
);
CREATE INDEX idx_ledger_lines_journal ON ledger_lines (journal_id);
CREATE INDEX idx_ledger_lines_account ON ledger_lines (account_id, entry_date, id);

CREATE TABLE ledger_daily (
    account_id uuid          NOT NULL REFERENCES ledger_accounts (id),
    day        date          NOT NULL,
    debit      numeric(20,2) NOT NULL DEFAULT 0,
    credit     numeric(20,2) NOT NULL DEFAULT 0,
    branch_id  uuid          REFERENCES branches (id),
    CONSTRAINT uq_ledger_daily UNIQUE NULLS NOT DISTINCT (account_id, day, branch_id)
);

-- A journal's lines come in one statement: refuse them unless they balance,
-- then add them to the day's totals.
CREATE FUNCTION ledger_lines_post() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM new_rows GROUP BY journal_id HAVING sum(debit) <> sum(credit)) THEN
        RAISE EXCEPTION 'journal does not balance';
    END IF;
    INSERT INTO ledger_daily AS d (account_id, day, branch_id, debit, credit)
    SELECT account_id, entry_date, branch_id, sum(debit), sum(credit) FROM new_rows
    GROUP BY account_id, entry_date, branch_id ORDER BY account_id, entry_date, branch_id
    ON CONFLICT (account_id, day, branch_id) DO UPDATE
        SET debit = d.debit + EXCLUDED.debit, credit = d.credit + EXCLUDED.credit;
    RETURN NULL;
END $$;
CREATE TRIGGER ledger_lines_post AFTER INSERT ON ledger_lines
    REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION ledger_lines_post();

CREATE FUNCTION ledger_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the ledger is append-only: reverse the journal instead';
END $$;
CREATE TRIGGER ledger_lines_append_only BEFORE UPDATE OR DELETE ON ledger_lines
    FOR EACH STATEMENT EXECUTE FUNCTION ledger_append_only();
CREATE TRIGGER ledger_journals_append_only BEFORE UPDATE OR DELETE ON ledger_journals
    FOR EACH STATEMENT EXECUTE FUNCTION ledger_append_only();

-- Documents waiting for their journal ------------------------------------------

CREATE TABLE ledger_queue (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source     text        NOT NULL,
    source_id  uuid        NOT NULL,
    is_void    boolean     NOT NULL DEFAULT false,
    -- Stock comes one movement at a time; those of one transaction share a journal.
    movement_id uuid,
    tx_id      bigint      NOT NULL DEFAULT txid_current(),
    created_at timestamptz NOT NULL DEFAULT now(),
    attempts   integer     NOT NULL DEFAULT 0,
    retry_at   timestamptz NOT NULL DEFAULT now(),
    error      text        NOT NULL DEFAULT ''
);
CREATE INDEX idx_ledger_queue_failed ON ledger_queue (id) WHERE attempts > 0;

-- Arguments: source, the status that posts, the status that voids.
CREATE FUNCTION ledger_enqueue_status() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF OLD.status = NEW.status THEN RETURN NULL; END IF;
    END IF;
    IF NEW.status = TG_ARGV[1] OR NEW.status = TG_ARGV[2] THEN
        INSERT INTO ledger_queue (source, source_id, is_void)
        VALUES (TG_ARGV[0], NEW.id, NEW.status IS NOT DISTINCT FROM TG_ARGV[2]);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER ledger_enqueue AFTER INSERT OR UPDATE OF status ON payments
    FOR EACH ROW EXECUTE FUNCTION ledger_enqueue_status('order_payment', 'paid');
CREATE TRIGGER ledger_enqueue_completed AFTER INSERT OR UPDATE OF status ON orders
    FOR EACH ROW EXECUTE FUNCTION ledger_enqueue_status('order_completed', 'COMPLETED');
CREATE TRIGGER ledger_enqueue_cancelled AFTER UPDATE OF status ON orders
    FOR EACH ROW WHEN (NEW.paid_at IS NOT NULL)
    EXECUTE FUNCTION ledger_enqueue_status('order_cancelled', 'CANCELLED');
CREATE TRIGGER ledger_enqueue AFTER INSERT OR UPDATE OF status ON purchases
    FOR EACH ROW EXECUTE FUNCTION ledger_enqueue_status('purchase', 'posted', 'voided');
CREATE TRIGGER ledger_enqueue AFTER INSERT OR UPDATE OF status ON purchase_returns
    FOR EACH ROW EXECUTE FUNCTION ledger_enqueue_status('purchase_return', 'posted');
-- Debt settled by returned goods has no money: the return's journal covers it.
CREATE TRIGGER ledger_enqueue AFTER INSERT OR UPDATE OF status ON supplier_payments
    FOR EACH ROW WHEN (NEW.cash_account_id IS NOT NULL)
    EXECUTE FUNCTION ledger_enqueue_status('supplier_payment', 'posted', 'voided');
CREATE TRIGGER ledger_enqueue AFTER INSERT OR UPDATE OF status ON cash_transactions
    FOR EACH ROW EXECUTE FUNCTION ledger_enqueue_status('cash_transaction', 'posted', 'voided');
CREATE TRIGGER ledger_enqueue AFTER INSERT OR UPDATE OF status ON clearing_settlements
    FOR EACH ROW EXECUTE FUNCTION ledger_enqueue_status('clearing_settlement', 'posted', 'cancelled');

CREATE FUNCTION ledger_enqueue_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO ledger_queue (source, source_id) VALUES (TG_ARGV[0], NEW.id);
    RETURN NULL;
END $$;
CREATE TRIGGER ledger_enqueue AFTER INSERT ON order_refunds
    FOR EACH ROW EXECUTE FUNCTION ledger_enqueue_insert('order_refund');
CREATE TRIGGER ledger_enqueue AFTER INSERT ON cash_account_entries
    FOR EACH ROW WHEN (NEW.entry_type = 'opening') EXECUTE FUNCTION ledger_enqueue_insert('cash_opening');

-- Purchases and their returns take the stock's cost into their own journal,
-- and a transfer changes no value: only one between branches has a journal
-- (migration 2027010101).
CREATE FUNCTION ledger_enqueue_movement() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO ledger_queue (source, source_id, movement_id)
    VALUES (CASE NEW.reference_type WHEN 'order' THEN 'order_stock' ELSE NEW.reference_type END, NEW.reference_id, NEW.id);
    RETURN NULL;
END $$;
CREATE TRIGGER ledger_enqueue AFTER INSERT ON stock_movements
    FOR EACH ROW WHEN (NEW.reference_type IN ('order', 'stock_adjustment', 'stock_opname') AND NEW.total_cost <> 0)
    EXECUTE FUNCTION ledger_enqueue_movement();

INSERT INTO document_number_configs (doc_type, prefix) VALUES ('JOURNAL', 'JU');
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TRIGGER IF EXISTS ledger_enqueue ON payments;
DROP TRIGGER IF EXISTS ledger_enqueue_completed ON orders;
DROP TRIGGER IF EXISTS ledger_enqueue_cancelled ON orders;
DROP TRIGGER IF EXISTS ledger_enqueue ON purchases;
DROP TRIGGER IF EXISTS ledger_enqueue ON purchase_returns;
DROP TRIGGER IF EXISTS ledger_enqueue ON supplier_payments;
DROP TRIGGER IF EXISTS ledger_enqueue ON cash_transactions;
DROP TRIGGER IF EXISTS ledger_enqueue ON clearing_settlements;
DROP TRIGGER IF EXISTS ledger_enqueue ON order_refunds;
DROP TRIGGER IF EXISTS ledger_enqueue ON cash_account_entries;
DROP TRIGGER IF EXISTS ledger_enqueue ON stock_movements;
DROP TABLE IF EXISTS ledger_queue, ledger_daily, ledger_lines, ledger_journals, ledger_state, ledger_links, ledger_accounts;
DROP FUNCTION IF EXISTS ledger_enqueue_status, ledger_enqueue_insert, ledger_enqueue_movement, ledger_lines_post, ledger_append_only;
DELETE FROM document_sequences WHERE doc_type = 'JOURNAL';
DELETE FROM document_number_configs WHERE doc_type = 'JOURNAL';
`)
		},
	}
}
