package migration

import "database/sql"

func flashSalesMigration() Migration {
	return Migration{
		Version:     "2026122811",
		Description: "create flash sales",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Flash sales (RFC 0009): a scheduled session selling chosen variants at a
-- special price, up to a quota. Active sessions never overlap (checked by the
-- usecase), so a variant has at most one live offer.
CREATE TABLE flash_sales (
    id         uuid        PRIMARY KEY,
    title      text        NOT NULL,
    starts_at  timestamptz NOT NULL,
    ends_at    timestamptz NOT NULL,
    is_active  boolean     NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_flash_sales_window CHECK (starts_at < ends_at)
);
CREATE INDEX idx_flash_sales_window ON flash_sales (starts_at, ends_at) WHERE is_active;

CREATE TABLE flash_sale_items (
    id                 uuid          PRIMARY KEY,
    flash_sale_id      uuid          NOT NULL REFERENCES flash_sales (id) ON DELETE CASCADE,
    variant_id         uuid          NOT NULL REFERENCES product_variants (id),
    flash_price        numeric(18,2) NOT NULL,
    quota              int           NOT NULL,
    sold               int           NOT NULL DEFAULT 0,
    per_customer_limit int,
    sort_order         int           NOT NULL DEFAULT 0,
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_flash_sale_items_variant UNIQUE (flash_sale_id, variant_id),
    CONSTRAINT ck_flash_sale_items_price CHECK (flash_price > 0),
    CONSTRAINT ck_flash_sale_items_quota CHECK (quota > 0 AND sold >= 0 AND sold <= quota),
    CONSTRAINT ck_flash_sale_items_limit CHECK (per_customer_limit IS NULL OR per_customer_limit > 0)
);
CREATE INDEX idx_flash_sale_items_variant ON flash_sale_items (variant_id);

-- The offer an order item was sold under: quota goes back through it, and the
-- per-customer limit counts it. An item with nothing sold may be removed from
-- its session even after orders that expired: the link is then cleared.
ALTER TABLE order_items ADD COLUMN flash_sale_item_id uuid REFERENCES flash_sale_items (id) ON DELETE SET NULL;
CREATE INDEX idx_order_items_flash ON order_items (flash_sale_item_id) WHERE flash_sale_item_id IS NOT NULL;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
ALTER TABLE order_items DROP COLUMN IF EXISTS flash_sale_item_id;
DROP TABLE IF EXISTS flash_sale_items;
DROP TABLE IF EXISTS flash_sales;
`)
		},
	}
}
