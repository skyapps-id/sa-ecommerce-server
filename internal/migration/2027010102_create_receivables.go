package migration

import "database/sql"

// receivablesMigration creates what customers pay later on store sales on
// credit (RFC 0029).
func receivablesMigration() Migration {
	return Migration{
		Version:     "2027010102",
		Description: "create payments on credit sales",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Money a customer pays later, on one or more sales of one branch.
CREATE TABLE receivable_payments (
    id              uuid          PRIMARY KEY,
    client_id       text          NOT NULL UNIQUE,
    number          text          NOT NULL UNIQUE,
    customer_id     uuid          NOT NULL REFERENCES customers (id),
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
CREATE INDEX idx_receivable_payments_customer ON receivable_payments (customer_id, created_at DESC);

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
			return exec(tx, `
DROP TABLE IF EXISTS receivable_allocations, receivable_payments;
DELETE FROM document_sequences WHERE doc_type = 'RECEIVABLE_PAYMENT';
DELETE FROM document_number_configs WHERE doc_type = 'RECEIVABLE_PAYMENT';
DELETE FROM ledger_accounts a WHERE system_key = 'receivable'
   AND NOT EXISTS (SELECT 1 FROM ledger_lines l WHERE l.account_id = a.id);
UPDATE ledger_accounts SET system_key = NULL WHERE system_key = 'receivable';
`)
		},
	}
}
