package migration

import "database/sql"

// ledgerFiscalYearMigration lets the books' year start in any month (RFC 0017 §7).
func ledgerFiscalYearMigration() Migration {
	return Migration{
		Version:     "2026123003",
		Description: "create the ledger's fiscal year",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE ledger_fiscal_year (
    only_row    boolean  PRIMARY KEY DEFAULT true CHECK (only_row),
    start_month smallint NOT NULL DEFAULT 1 CHECK (start_month BETWEEN 1 AND 12)
);
INSERT INTO ledger_fiscal_year DEFAULT VALUES;

-- The first day of the fiscal year a day falls in.
CREATE FUNCTION ledger_year_start(d date) RETURNS date LANGUAGE sql STABLE AS $$
    SELECT make_date(CAST(extract(year FROM d) AS integer) - CASE WHEN extract(month FROM d) < start_month THEN 1 ELSE 0 END,
                     start_month, 1)
    FROM ledger_fiscal_year
$$;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP FUNCTION IF EXISTS ledger_year_start;
DROP TABLE IF EXISTS ledger_fiscal_year;
`)
		},
	}
}
