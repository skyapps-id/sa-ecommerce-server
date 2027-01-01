package migration

import "database/sql"

// receivablesMigration adds store sales on credit, the buyers who owe them and
// what they pay later (RFC 0029).
func receivablesMigration() Migration {
	return Migration{
		Version:     "2027010102",
		Description: "create store buyers, credit sales and their payments",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE store_buyers (
    id           uuid          PRIMARY KEY,
    name         text          NOT NULL CHECK (name <> ''),
    phone        text          NOT NULL DEFAULT '',
    address      text          NOT NULL DEFAULT '',
    notes        text          NOT NULL DEFAULT '',
    -- The most they may owe at once; NULL is no limit.
    credit_limit numeric(18,2) CHECK (credit_limit >= 0),
    is_active    boolean       NOT NULL DEFAULT true,
    created_at   timestamptz   NOT NULL DEFAULT now(),
    updated_at   timestamptz   NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_store_buyers_phone ON store_buyers (phone) WHERE phone <> '';
CREATE INDEX idx_store_buyers_name ON store_buyers (lower(name));

ALTER TABLE store_sales
    DROP CONSTRAINT store_sales_payment_method_check,
    ADD CONSTRAINT store_sales_payment_method_check CHECK (payment_method IN ('cash','transfer','qris','credit')),
    -- A credit sale has an account only for its down payment.
    ALTER COLUMN cash_account_id DROP NOT NULL,
    ADD COLUMN buyer_id    uuid          REFERENCES store_buyers (id),
    ADD COLUMN due_date    date,
    ADD COLUMN down_amount numeric(18,2) NOT NULL DEFAULT 0 CHECK (down_amount >= 0),
    -- owed_amount is what the buyer still has to pay now: 0 until it is posted.
    ADD COLUMN owed_amount numeric(18,2) NOT NULL DEFAULT 0,
    ADD CONSTRAINT ck_store_sales_credit CHECK (CASE WHEN payment_method = 'credit'
        THEN buyer_id IS NOT NULL AND due_date >= business_date AND (down_amount = 0 OR cash_account_id IS NOT NULL)
        ELSE cash_account_id IS NOT NULL AND due_date IS NULL AND down_amount = 0 AND owed_amount = 0 END),
    ADD CONSTRAINT ck_store_sales_owed CHECK (owed_amount BETWEEN 0 AND total_amount AND (status = 'posted' OR owed_amount = 0));
CREATE INDEX idx_store_sales_owed ON store_sales (buyer_id, due_date) WHERE owed_amount > 0;
CREATE INDEX idx_store_sales_buyer ON store_sales (buyer_id) WHERE buyer_id IS NOT NULL;

-- A return first takes off what is still owed; only the rest is paid out.
ALTER TABLE store_sale_returns
    ALTER COLUMN cash_account_id DROP NOT NULL,
    ADD COLUMN debt_amount numeric(18,2) NOT NULL DEFAULT 0 CHECK (debt_amount BETWEEN 0 AND total_amount),
    ADD CONSTRAINT ck_store_sale_returns_cash CHECK (debt_amount = total_amount OR cash_account_id IS NOT NULL);

-- Money a buyer pays later, on one or more sales of one branch.
CREATE TABLE receivable_payments (
    id              uuid          PRIMARY KEY,
    client_id       text          NOT NULL UNIQUE,
    number          text          NOT NULL UNIQUE,
    buyer_id        uuid          NOT NULL REFERENCES store_buyers (id),
    branch_id       uuid          NOT NULL REFERENCES branches (id),
    business_date   date          NOT NULL,
    method          text          NOT NULL CHECK (method IN ('cash','transfer','qris')),
    cash_account_id uuid          NOT NULL REFERENCES cash_accounts (id),
    amount          numeric(18,2) NOT NULL CHECK (amount > 0),
    reference       text          NOT NULL DEFAULT '',
    notes           text          NOT NULL DEFAULT '',
    status          text          NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','voided')),
    created_by      uuid          REFERENCES admins (id),
    created_at      timestamptz   NOT NULL DEFAULT now(),
    voided_by       uuid          REFERENCES admins (id),
    voided_at       timestamptz,
    void_reason     text          NOT NULL DEFAULT ''
);
CREATE INDEX idx_receivable_payments_list ON receivable_payments (created_at DESC);
CREATE INDEX idx_receivable_payments_buyer ON receivable_payments (buyer_id, created_at DESC);

CREATE TABLE receivable_allocations (
    receivable_payment_id uuid          NOT NULL REFERENCES receivable_payments (id) ON DELETE CASCADE,
    store_sale_id         uuid          NOT NULL REFERENCES store_sales (id),
    amount                numeric(18,2) NOT NULL CHECK (amount > 0),
    PRIMARY KEY (receivable_payment_id, store_sale_id)
);
CREATE INDEX idx_receivable_allocations_sale ON receivable_allocations (store_sale_id);

INSERT INTO document_number_configs (doc_type, prefix) VALUES ('RECEIVABLE_PAYMENT', 'PP');
INSERT INTO ledger_accounts (code, name, name_en, type, system_key)
SELECT CASE WHEN EXISTS (SELECT 1 FROM ledger_accounts WHERE code = '1-1202') THEN '1-1202.1' ELSE '1-1202' END,
       'Piutang Usaha', 'Trade Receivables', 'receivable', 'receivable';
`)
		},
		Down: func(tx *sql.Tx) error {
			// Refuses while there are credit sales: they have no account to go back to.
			return exec(tx, `
DROP TABLE IF EXISTS receivable_allocations, receivable_payments;
ALTER TABLE store_sale_returns
    DROP CONSTRAINT ck_store_sale_returns_cash, DROP COLUMN debt_amount, ALTER COLUMN cash_account_id SET NOT NULL;
ALTER TABLE store_sales
    DROP CONSTRAINT ck_store_sales_credit, DROP CONSTRAINT ck_store_sales_owed,
    DROP CONSTRAINT store_sales_payment_method_check,
    ADD CONSTRAINT store_sales_payment_method_check CHECK (payment_method IN ('cash','transfer','qris')),
    DROP COLUMN buyer_id, DROP COLUMN due_date, DROP COLUMN down_amount, DROP COLUMN owed_amount,
    ALTER COLUMN cash_account_id SET NOT NULL;
DROP TABLE IF EXISTS store_buyers;
DELETE FROM document_sequences WHERE doc_type = 'RECEIVABLE_PAYMENT';
DELETE FROM document_number_configs WHERE doc_type = 'RECEIVABLE_PAYMENT';
DELETE FROM ledger_accounts a WHERE system_key = 'receivable'
   AND NOT EXISTS (SELECT 1 FROM ledger_lines l WHERE l.account_id = a.id);
UPDATE ledger_accounts SET system_key = NULL WHERE system_key = 'receivable';
`)
		},
	}
}
