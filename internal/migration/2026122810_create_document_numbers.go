package migration

import "database/sql"

func documentNumbersMigration() Migration {
	return Migration{
		Version:     "2026122810",
		Description: "create document numbering",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Document numbering (SA-POS RFC-003 Bagian 3).
CREATE TABLE document_number_configs (
    doc_type     text        PRIMARY KEY,
    prefix       text        NOT NULL CHECK (length(prefix) <= 15),
    format       text        NOT NULL DEFAULT '{PREFIX}-{YYYY}-{SEQ}' CHECK (position('{SEQ}' in format) > 0),
    padding      smallint    NOT NULL DEFAULT 5 CHECK (padding BETWEEN 1 AND 9),
    start_number integer     NOT NULL DEFAULT 1 CHECK (start_number >= 0),
    increment_by integer     NOT NULL DEFAULT 1 CHECK (increment_by >= 1),
    reset_period text        NOT NULL DEFAULT 'yearly' CHECK (reset_period IN ('daily','monthly','yearly','never')),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE document_sequences (
    doc_type    text        NOT NULL REFERENCES document_number_configs (doc_type),
    period_key  text        NOT NULL,
    last_number integer     NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (doc_type, period_key)
);

INSERT INTO document_number_configs (doc_type, prefix) VALUES
    ('STOCK_ADJUSTMENT', 'ADJ'),
    ('STOCK_OPNAME', 'OPN'),
    ('STOCK_TRANSFER', 'TRF'),
    ('PURCHASE', 'PB'),
    ('PURCHASE_RETURN', 'RB'),
    ('SUPPLIER_PAYMENT', 'BH'),
    ('CASH_TX', 'KB'),
    ('CLEARING_SETTLEMENT', 'PC'),
    ('BANK_RECONCILIATION', 'REK');
INSERT INTO document_number_configs (doc_type, prefix, format, padding, reset_period)
VALUES ('SUPPLIER', 'SUP', '{PREFIX}-{SEQ}', 4, 'never');
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS document_sequences;
DROP TABLE IF EXISTS document_number_configs;
`)
		},
	}
}
