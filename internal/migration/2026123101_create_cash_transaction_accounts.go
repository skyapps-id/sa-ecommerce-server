package migration

import "database/sql"

// cashTransactionAccountsMigration lets money go straight to a balance sheet
// account (RFC 0012 §3), and adds what is owed to couriers (RFC 0017 §4).
func cashTransactionAccountsMigration() Migration {
	return Migration{
		Version:     "2026123101",
		Description: "create cash transaction accounts and the courier payable account",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- The other side of an account_out or account_in: an asset bought, a loan, VAT paid.
CREATE TABLE cash_transaction_accounts (
    cash_transaction_id uuid PRIMARY KEY REFERENCES cash_transactions (id) ON DELETE CASCADE,
    ledger_account_id   uuid NOT NULL REFERENCES ledger_accounts (id)
);
CREATE INDEX idx_cash_transaction_accounts_account ON cash_transaction_accounts (ledger_account_id);

INSERT INTO ledger_accounts (code, name, name_en, type, system_key)
SELECT CASE WHEN EXISTS (SELECT 1 FROM ledger_accounts WHERE code = '2-1102') THEN '2-1102.1' ELSE '2-1102' END,
       'Hutang Ongkir Kurir', 'Courier Payable', 'payable', 'courier_payable';
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS cash_transaction_accounts;
DELETE FROM ledger_accounts a WHERE system_key = 'courier_payable'
   AND NOT EXISTS (SELECT 1 FROM ledger_lines l WHERE l.account_id = a.id);
UPDATE ledger_accounts SET system_key = NULL WHERE system_key = 'courier_payable';
`)
		},
	}
}
