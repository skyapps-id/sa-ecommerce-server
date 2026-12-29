package migration

import "database/sql"

func invoicesMigration() Migration {
	return Migration{
		Version:     "2026122913",
		Description: "create invoices and number the orders already paid",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- One invoice per paid order (RFC 0004 §5), numbered in sequence inside the
-- transaction that marks the order paid. Everything else on it is the order's.
CREATE TABLE invoices (
    order_id  uuid        PRIMARY KEY REFERENCES orders (id),
    number    text        NOT NULL UNIQUE CHECK (number <> ''),
    issued_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO document_number_configs (doc_type, prefix) VALUES ('SALES_INVOICE', 'INV');

-- Orders paid before invoices existed, in the order they were paid (WIB years).
INSERT INTO invoices (order_id, number, issued_at)
SELECT id, 'INV-' || y || '-' || lpad(n::text, greatest(5, length(n::text)), '0'), paid_at
FROM (
    SELECT id, paid_at, to_char(paid_at AT TIME ZONE 'Asia/Jakarta', 'YYYY') AS y,
           row_number() OVER (PARTITION BY to_char(paid_at AT TIME ZONE 'Asia/Jakarta', 'YYYY')
                              ORDER BY paid_at, id) AS n
    FROM orders WHERE paid_at IS NOT NULL
) paid;
INSERT INTO document_sequences (doc_type, period_key, last_number)
SELECT 'SALES_INVOICE', to_char(issued_at AT TIME ZONE 'Asia/Jakarta', 'YYYY'), count(*)
FROM invoices GROUP BY 2;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS invoices;
DELETE FROM document_sequences WHERE doc_type = 'SALES_INVOICE';
DELETE FROM document_number_configs WHERE doc_type = 'SALES_INVOICE';
`)
		},
	}
}
