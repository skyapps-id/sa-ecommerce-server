package migration

import "database/sql"

// variantBarcodeMigration adds the optional manufacturer barcode of a variant,
// scanned to find it in stock documents and purchases (RFC 0010).
func variantBarcodeMigration() Migration {
	return Migration{
		Version:     "2026122904",
		Description: "add product variant barcode",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
ALTER TABLE product_variants
    ADD COLUMN barcode text CHECK (barcode ~ '^([0-9]{8}|[0-9]{12,14})$');
CREATE UNIQUE INDEX uq_product_variants_barcode ON product_variants (barcode);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `ALTER TABLE product_variants DROP COLUMN IF EXISTS barcode;`)
		},
	}
}
