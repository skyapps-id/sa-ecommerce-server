package migration

import "database/sql"

func translationsMigration() Migration {
	return Migration{
		Version:     "2026122803",
		Description: "add translations to products and categories",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Content in languages other than the default (RFC 0005 L4), e.g.
-- {"en": {"name": "...", "slug": "..."}}. Slugs share one namespace across
-- languages; the usecase checks other rows, these indexes catch races.
ALTER TABLE categories ADD COLUMN translations jsonb NOT NULL DEFAULT '{}';
ALTER TABLE products   ADD COLUMN translations jsonb NOT NULL DEFAULT '{}';

CREATE UNIQUE INDEX uq_categories_slug_en ON categories ((translations->'en'->>'slug'));
CREATE UNIQUE INDEX uq_products_slug_en ON products ((translations->'en'->>'slug'));
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP INDEX IF EXISTS uq_products_slug_en;
DROP INDEX IF EXISTS uq_categories_slug_en;
ALTER TABLE products   DROP COLUMN IF EXISTS translations;
ALTER TABLE categories DROP COLUMN IF EXISTS translations;
`)
		},
	}
}
