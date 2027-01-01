package migration

import "database/sql"

func productsMigration() Migration {
	return Migration{
		Version:     "2026122803",
		Description: "create products, variants, units per variant and images",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Catalog (RFC 0004 §1). Every product has at least one variant; price, weight
-- and unit live on the variant, stock in stock_balances (RFC 0010).
CREATE TABLE products (
    id             uuid          PRIMARY KEY,
    category_id    uuid          NOT NULL REFERENCES categories (id) ON DELETE RESTRICT,
    name           text          NOT NULL,
    slug           text          NOT NULL,
    description    text          NOT NULL DEFAULT '',
    status         text          NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'archived')),
    option_names   jsonb         NOT NULL DEFAULT '[]',
    -- Content in other languages (RFC 0005 L4), like categories.
    translations   jsonb         NOT NULL DEFAULT '{}',
    -- Cost method and lot tracking lock once the product has movements (RFC 0010 §5–6).
    cost_method    text          NOT NULL DEFAULT 'average' CHECK (cost_method IN ('average','fifo')),
    is_lot_tracked boolean       NOT NULL DEFAULT false,
    -- Pages in other online shops by code (RFC 0013), e.g. {"shopee": "https://..."}.
    shop_links     jsonb         NOT NULL DEFAULT '{}',
    -- Sold only in those shops: the website shows it but takes no orders for it.
    shop_only      boolean       NOT NULL DEFAULT false,
    min_stock_qty  numeric(14,3) CHECK (min_stock_qty IS NULL OR min_stock_qty >= 0),
    created_at     timestamptz   NOT NULL DEFAULT now(),
    updated_at     timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_products_shop_only CHECK (NOT shop_only OR shop_links <> '{}')
);

CREATE UNIQUE INDEX uq_products_slug ON products (slug);
CREATE UNIQUE INDEX uq_products_slug_en ON products ((translations->'en'->>'slug'));
CREATE INDEX idx_products_category_id ON products (category_id);
CREATE INDEX idx_products_status_created_at ON products (status, created_at DESC);
-- The list is newest first; with several statuses the index above cannot return it in order.
CREATE INDEX idx_products_created ON products (created_at DESC, id DESC);

CREATE TABLE product_variants (
    id                 uuid          PRIMARY KEY,
    product_id         uuid          NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    sku                text          NOT NULL,
    -- The manufacturer's barcode, scanned to find the variant in stock documents and purchases.
    barcode            text          CHECK (barcode ~ '^([0-9]{8}|[0-9]{12,14})$'),
    options            jsonb         NOT NULL DEFAULT '{}',
    price              numeric(18,2) NOT NULL CHECK (price > 0),
    compare_at_price   numeric(18,2) CHECK (compare_at_price IS NULL OR compare_at_price > price),
    weight_gram        integer       NOT NULL CHECK (weight_gram > 0),
    uom_id             uuid          NOT NULL REFERENCES units_of_measure (id),
    last_purchase_cost numeric(18,4),
    last_purchase_at   date,
    is_active          boolean       NOT NULL DEFAULT true,
    sort_order         integer       NOT NULL DEFAULT 0,
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_product_variants_sku ON product_variants (sku);
CREATE UNIQUE INDEX uq_product_variants_options ON product_variants (product_id, options);
CREATE UNIQUE INDEX uq_product_variants_barcode ON product_variants (barcode);

-- Other units of a variant, each with its factor to the base unit.
CREATE TABLE product_variant_units (
    id         uuid          PRIMARY KEY,
    variant_id uuid          NOT NULL REFERENCES product_variants (id) ON DELETE CASCADE,
    uom_id     uuid          NOT NULL REFERENCES units_of_measure (id),
    factor     numeric(18,6) NOT NULL CHECK (factor > 0),
    created_at timestamptz   NOT NULL DEFAULT now(),
    updated_at timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_product_variant_units UNIQUE (variant_id, uom_id)
);

CREATE TABLE product_images (
    id         uuid        PRIMARY KEY,
    product_id uuid        NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    url        text        NOT NULL,
    alt        text        NOT NULL DEFAULT '',
    sort_order integer     NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_product_images_product_id ON product_images (product_id, sort_order);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS product_images;
DROP TABLE IF EXISTS product_variant_units;
DROP TABLE IF EXISTS product_variants;
DROP TABLE IF EXISTS products;
`)
		},
	}
}
