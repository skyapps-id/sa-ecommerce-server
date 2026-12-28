package migration

import "database/sql"

func productsMigration() Migration {
	return Migration{
		Version:     "2026122802",
		Description: "create products, variants, images and stock movements",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Catalog (RFC 0004 §1). Every product has at least one variant; price,
-- weight and stock live on the variant.
CREATE TABLE products (
    id           uuid        PRIMARY KEY,
    category_id  uuid        NOT NULL REFERENCES categories (id) ON DELETE RESTRICT,
    name         text        NOT NULL,
    slug         text        NOT NULL,
    description  text        NOT NULL DEFAULT '',
    status       text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'archived')),
    option_names jsonb       NOT NULL DEFAULT '[]',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_products_slug ON products (slug);
CREATE INDEX idx_products_category_id ON products (category_id);
CREATE INDEX idx_products_status_created_at ON products (status, created_at DESC);

CREATE TABLE product_variants (
    id               uuid        PRIMARY KEY,
    product_id       uuid        NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    sku              text        NOT NULL,
    options          jsonb       NOT NULL DEFAULT '{}',
    price            numeric(18,2) NOT NULL CHECK (price > 0),
    compare_at_price numeric(18,2) CHECK (compare_at_price IS NULL OR compare_at_price > price),
    weight_gram      integer     NOT NULL CHECK (weight_gram > 0),
    stock_on_hand    integer     NOT NULL DEFAULT 0,
    stock_reserved   integer     NOT NULL DEFAULT 0,
    is_active        boolean     NOT NULL DEFAULT true,
    sort_order       integer     NOT NULL DEFAULT 0,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_product_variants_stock CHECK (stock_reserved >= 0 AND stock_on_hand >= stock_reserved)
);

CREATE UNIQUE INDEX uq_product_variants_sku ON product_variants (sku);
CREATE UNIQUE INDEX uq_product_variants_options ON product_variants (product_id, options);

CREATE TABLE product_images (
    id         uuid        PRIMARY KEY,
    product_id uuid        NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    url        text        NOT NULL,
    alt        text        NOT NULL DEFAULT '',
    sort_order integer     NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_product_images_product_id ON product_images (product_id, sort_order);

-- Stock ledger (RFC 0004 §2): every change to on_hand or reserved.
CREATE TABLE stock_movements (
    id             uuid        PRIMARY KEY,
    variant_id     uuid        NOT NULL REFERENCES product_variants (id) ON DELETE CASCADE,
    delta_on_hand  integer     NOT NULL,
    delta_reserved integer     NOT NULL DEFAULT 0,
    reason         text        NOT NULL,
    ref_type       text,
    ref_id         uuid,
    note           text        NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_stock_movements_variant_id ON stock_movements (variant_id, created_at DESC);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS stock_movements;
DROP TABLE IF EXISTS product_images;
DROP TABLE IF EXISTS product_variants;
DROP TABLE IF EXISTS products;
`)
		},
	}
}
