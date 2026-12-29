package migration

import "database/sql"

func paymentCodesMigration() Migration {
	return Migration{
		Version:     "2026122911",
		Description: "create payment codes",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- What the shopper pays with when the store itself shows it (RFC 0004 §5):
-- a virtual account number, or the text of a QRIS code. Attempts paid on the
-- gateway's own page have none.
CREATE TABLE payment_codes (
    payment_id uuid        PRIMARY KEY REFERENCES payments (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('va', 'qris')),
    code       text        NOT NULL CHECK (code <> ''),
    created_at timestamptz NOT NULL DEFAULT now()
);
-- Not unique: some banks give a shopper the same number again.
CREATE INDEX idx_payment_codes_code ON payment_codes (code);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `DROP TABLE IF EXISTS payment_codes;`)
		},
	}
}
