package migration

import "database/sql"

func categoriesMigration() Migration {
	return Migration{
		Version:     "2026122801",
		Description: "create categories table",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Product categories, nested through parent_id (RFC 0001: Catalog).
CREATE TABLE categories (
    id         uuid        PRIMARY KEY,
    parent_id  uuid        REFERENCES categories (id) ON DELETE RESTRICT,
    name       text        NOT NULL,
    slug       text        NOT NULL,
    is_active  boolean     NOT NULL DEFAULT true,
    sort_order integer     NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_categories_slug ON categories (slug);
CREATE INDEX idx_categories_parent_id ON categories (parent_id);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `DROP TABLE IF EXISTS categories;`)
		},
	}
}
