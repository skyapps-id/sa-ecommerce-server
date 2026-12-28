package migration

import "database/sql"

func cartsMigration() Migration {
	return Migration{
		Version:     "2026122806",
		Description: "create carts and cart_items",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Server-side carts (RFC 0004 §3). A guest cart is found by sha256(token) and
-- expires 30 days after its last change; a customer has at most one cart.
CREATE TABLE carts (
    id          uuid        PRIMARY KEY,
    token_hash  text,
    customer_id uuid        REFERENCES customers (id) ON DELETE CASCADE,
    expires_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_carts_owner CHECK ((token_hash IS NULL) <> (customer_id IS NULL))
);
CREATE UNIQUE INDEX uq_carts_token_hash ON carts (token_hash) WHERE token_hash IS NOT NULL;
CREATE UNIQUE INDEX uq_carts_customer_id ON carts (customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX idx_carts_expires_at ON carts (expires_at) WHERE expires_at IS NOT NULL;

-- Only the variant and quantity: price and stock are read from the catalog.
CREATE TABLE cart_items (
    id         uuid        PRIMARY KEY,
    cart_id    uuid        NOT NULL REFERENCES carts (id) ON DELETE CASCADE,
    variant_id uuid        NOT NULL REFERENCES product_variants (id) ON DELETE CASCADE,
    quantity   int         NOT NULL CHECK (quantity BETWEEN 1 AND 99),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_cart_items_cart_variant ON cart_items (cart_id, variant_id);
CREATE INDEX idx_cart_items_variant_id ON cart_items (variant_id);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS cart_items;
DROP TABLE IF EXISTS carts;
`)
		},
	}
}
