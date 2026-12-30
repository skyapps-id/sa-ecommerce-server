package migration

import "database/sql"

func productsCategoryIndexMigration() Migration {
	return Migration{
		Version:     "2026122917",
		Description: "index products by category and age for related products",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Related products read the neighbours in age within one category (RFC 0004 §1).
CREATE INDEX idx_products_category_created ON products (category_id, status, created_at DESC, id DESC);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `DROP INDEX IF EXISTS idx_products_category_created;`)
		},
	}
}
