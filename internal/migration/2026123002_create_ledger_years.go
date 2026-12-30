package migration

import "database/sql"

// ledgerYearsMigration is the yearly closing of RFC 0017 §7.
func ledgerYearsMigration() Migration {
	return Migration{
		Version:     "2026123002",
		Description: "create the ledger's yearly closings",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE ledger_years (
    year       integer       PRIMARY KEY,
    -- NULL when the year had no income or expenses to close.
    journal_id uuid          UNIQUE REFERENCES ledger_journals (id),
    profit     numeric(20,2) NOT NULL,
    closed_by  uuid          REFERENCES admins (id),
    closed_at  timestamptz   NOT NULL DEFAULT now()
);

-- SA-ERP's code, unless someone already took it.
INSERT INTO ledger_accounts (code, name, name_en, type, system_key)
SELECT CASE WHEN EXISTS (SELECT 1 FROM ledger_accounts WHERE code = '3-1002') THEN '3-1002.1' ELSE '3-1002' END,
       'Laba Ditahan', 'Retained Earnings', 'equity', 'retained_earnings';
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS ledger_years;
DELETE FROM ledger_accounts a WHERE system_key = 'retained_earnings'
   AND NOT EXISTS (SELECT 1 FROM ledger_lines l WHERE l.account_id = a.id);
UPDATE ledger_accounts SET system_key = NULL WHERE system_key = 'retained_earnings';
`)
		},
	}
}
