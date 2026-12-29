package migration

import "database/sql"

func productSnapshotsMigration() Migration {
	return Migration{
		Version:     "2026122914",
		Description: "create product snapshots of ordered items",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- What the product page showed when an item was ordered (RFC 0004 §4). Orders
-- of an unchanged product share one row: the hash finds it.
CREATE TABLE product_snapshots (
    id           uuid        PRIMARY KEY,
    product_id   uuid        NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    content      jsonb       NOT NULL,
    content_hash text        NOT NULL GENERATED ALWAYS AS (md5(content::text)) STORED,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_product_snapshots UNIQUE (product_id, content_hash)
);

-- The rest of what was shown for the item; its price, label and SKU are on order_items.
CREATE TABLE order_item_snapshots (
    order_item_id    uuid          PRIMARY KEY REFERENCES order_items (id) ON DELETE CASCADE,
    snapshot_id      uuid          NOT NULL REFERENCES product_snapshots (id),
    options          jsonb         NOT NULL DEFAULT '{}',
    compare_at_price numeric(18,2)
);
CREATE INDEX idx_order_item_snapshots_snapshot ON order_item_snapshots (snapshot_id);

-- The content to copy, as the product is now.
CREATE VIEW product_contents AS
SELECT p.id AS product_id, jsonb_build_object(
    'name', p.name, 'slug', p.slug, 'description', p.description,
    'option_names', p.option_names, 'translations', p.translations,
    'category', jsonb_build_object('name', c.name, 'translations', c.translations),
    'images', COALESCE((SELECT jsonb_agg(jsonb_build_object('url', i.url, 'alt', i.alt) ORDER BY i.sort_order, i.id)
                        FROM product_images i WHERE i.product_id = p.id), '[]')) AS content
FROM products p JOIN categories c ON c.id = p.category_id;

-- Orders from before: only where the product has not been saved since, so that
-- its content now is what the shopper saw. The others stay without a snapshot.
CREATE TEMP TABLE unchanged_items AS
SELECT oi.id, oi.product_id, v.options,
       CASE WHEN oi.price = v.price THEN v.compare_at_price
            WHEN oi.price < v.price THEN greatest(v.price, v.compare_at_price) END AS compare_at_price
FROM order_items oi
JOIN orders o ON o.id = oi.order_id
JOIN product_variants v ON v.id = oi.variant_id
JOIN products p ON p.id = oi.product_id AND p.updated_at <= o.created_at
JOIN categories c ON c.id = p.category_id AND c.updated_at <= o.created_at;
INSERT INTO product_snapshots (id, product_id, content)
SELECT gen_random_uuid(), product_id, content FROM product_contents
WHERE product_id IN (SELECT product_id FROM unchanged_items);
INSERT INTO order_item_snapshots (order_item_id, snapshot_id, options, compare_at_price)
SELECT u.id, s.id, u.options, u.compare_at_price
FROM unchanged_items u JOIN product_snapshots s ON s.product_id = u.product_id;
DROP TABLE unchanged_items;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP VIEW IF EXISTS product_contents;
DROP TABLE IF EXISTS order_item_snapshots;
DROP TABLE IF EXISTS product_snapshots;
`)
		},
	}
}
