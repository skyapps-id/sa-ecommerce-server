package migration

import "database/sql"

func specsMigration() Migration {
	return Migration{
		Version:     "2026122915",
		Description: "create product specifications and their rows per category",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Specifications of a product, such as RAM: 8 GB (RFC 0004 §1).
CREATE TABLE product_specs (
    product_id   uuid    NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    sort_order   integer NOT NULL,
    name         text    NOT NULL,
    value        text    NOT NULL,
    -- {"en": {"name": ..., "value": ...}}; a missing text falls back to the row.
    translations jsonb   NOT NULL DEFAULT '{}',
    -- Shown as a tile above the other rows; at most 4 per product.
    is_highlight boolean NOT NULL DEFAULT false,
    PRIMARY KEY (product_id, sort_order)
);

-- The rows the product form offers for a category and the ones below it.
CREATE TABLE category_specs (
    category_id  uuid    NOT NULL REFERENCES categories (id) ON DELETE CASCADE,
    sort_order   integer NOT NULL,
    name         text    NOT NULL,
    translations jsonb   NOT NULL DEFAULT '{}',
    is_highlight boolean NOT NULL DEFAULT false,
    PRIMARY KEY (category_id, sort_order)
);

-- Snapshots keep the specifications too. A product without any keeps the
-- content, and so the hash, that its earlier orders share.
CREATE OR REPLACE VIEW product_contents AS
SELECT p.id AS product_id, jsonb_build_object(
    'name', p.name, 'slug', p.slug, 'description', p.description,
    'option_names', p.option_names, 'translations', p.translations,
    'category', jsonb_build_object('name', c.name, 'translations', c.translations),
    'images', COALESCE((SELECT jsonb_agg(jsonb_build_object('url', i.url, 'alt', i.alt) ORDER BY i.sort_order, i.id)
                        FROM product_images i WHERE i.product_id = p.id), '[]'))
    || COALESCE((SELECT jsonb_build_object('specs', jsonb_agg(jsonb_build_object(
                     'name', s.name, 'value', s.value, 'translations', s.translations,
                     'is_highlight', s.is_highlight) ORDER BY s.sort_order))
                 FROM product_specs s WHERE s.product_id = p.id HAVING count(*) > 0), '{}') AS content
FROM products p JOIN categories c ON c.id = p.category_id;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE OR REPLACE VIEW product_contents AS
SELECT p.id AS product_id, jsonb_build_object(
    'name', p.name, 'slug', p.slug, 'description', p.description,
    'option_names', p.option_names, 'translations', p.translations,
    'category', jsonb_build_object('name', c.name, 'translations', c.translations),
    'images', COALESCE((SELECT jsonb_agg(jsonb_build_object('url', i.url, 'alt', i.alt) ORDER BY i.sort_order, i.id)
                        FROM product_images i WHERE i.product_id = p.id), '[]')) AS content
FROM products p JOIN categories c ON c.id = p.category_id;
DROP TABLE IF EXISTS category_specs;
DROP TABLE IF EXISTS product_specs;
`)
		},
	}
}
