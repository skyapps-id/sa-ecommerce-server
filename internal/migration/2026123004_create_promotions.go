package migration

import "database/sql"

func promotionsMigration() Migration {
	return Migration{
		Version:     "2026123004",
		Description: "create promotions and vouchers",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Promotions (RFC 0018): what an order must have, what it then gets off, and
-- how often. kind auto applies by itself, voucher needs one of its codes.
CREATE TABLE promotions (
    id                 uuid          PRIMARY KEY,
    kind               text          NOT NULL CHECK (kind IN ('auto','voucher')),
    status             text          NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','active','paused','ended')),
    -- Shown to shoppers; translations hold the other languages, e.g. {"en": {"name": "..."}}.
    name               text          NOT NULL,
    description        text          NOT NULL DEFAULT '',
    translations       jsonb         NOT NULL DEFAULT '{}',
    starts_at          timestamptz   NOT NULL,
    ends_at            timestamptz,
    priority           int           NOT NULL DEFAULT 0,
    is_combinable      boolean       NOT NULL DEFAULT false,
    -- A voucher shown in the store to everyone who may use it; false: only who knows the code.
    is_listed          boolean       NOT NULL DEFAULT true,
    audience           text          NOT NULL CHECK (audience IN ('everyone','members','new_customers','tiers','customers')),
    -- Loyalty tier ids (RFC 0015 L6); tiers live in store_settings.
    tier_ids           jsonb         NOT NULL DEFAULT '[]',
    scope              text          NOT NULL CHECK (scope IN ('all','categories','products')),
    -- Both count only the items in scope.
    min_spend          numeric(18,2) NOT NULL DEFAULT 0 CHECK (min_spend >= 0),
    min_quantity       int           NOT NULL DEFAULT 0 CHECK (min_quantity >= 0),
    reward             text          NOT NULL CHECK (reward IN ('percentage','fixed_amount','buy_x_get_y','free_shipping')),
    percent            numeric(5,2)  NOT NULL DEFAULT 0 CHECK (percent BETWEEN 0 AND 100),
    amount             numeric(18,2) NOT NULL DEFAULT 0 CHECK (amount >= 0),
    max_discount       numeric(18,2) CHECK (max_discount > 0),
    buy_quantity       int           NOT NULL DEFAULT 0 CHECK (buy_quantity >= 0),
    get_quantity       int           NOT NULL DEFAULT 0 CHECK (get_quantity >= 0),
    usage_limit        int           CHECK (usage_limit > 0),
    per_customer_limit int           CHECK (per_customer_limit > 0),
    -- Kept by the order flow, so nothing is counted when listing. used may pass
    -- usage_limit: an order paid after it expired is still honoured.
    used               int           NOT NULL DEFAULT 0 CHECK (used >= 0),
    discount_total     numeric(18,2) NOT NULL DEFAULT 0,
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_promotions_window CHECK (ends_at IS NULL OR starts_at < ends_at),
    CONSTRAINT ck_promotions_reward CHECK (CASE reward
        WHEN 'percentage' THEN percent > 0
        WHEN 'fixed_amount' THEN amount > 0
        WHEN 'buy_x_get_y' THEN buy_quantity > 0 AND get_quantity > 0
        ELSE true END)
);
CREATE INDEX idx_promotions_created ON promotions (created_at DESC, id DESC);
-- What every cart and checkout looks through.
CREATE INDEX idx_promotions_active ON promotions (kind, starts_at) WHERE status = 'active';

CREATE TABLE promotion_categories (
    promotion_id uuid NOT NULL REFERENCES promotions (id) ON DELETE CASCADE,
    category_id  uuid NOT NULL REFERENCES categories (id) ON DELETE CASCADE,
    PRIMARY KEY (promotion_id, category_id)
);
CREATE INDEX idx_promotion_categories_category ON promotion_categories (category_id);

-- is_excluded: left out of a wider scope.
CREATE TABLE promotion_products (
    promotion_id uuid    NOT NULL REFERENCES promotions (id) ON DELETE CASCADE,
    product_id   uuid    NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    is_excluded  boolean NOT NULL DEFAULT false,
    PRIMARY KEY (promotion_id, product_id)
);
CREATE INDEX idx_promotion_products_product ON promotion_products (product_id);

CREATE TABLE promotion_customers (
    promotion_id uuid NOT NULL REFERENCES promotions (id) ON DELETE CASCADE,
    customer_id  uuid NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    PRIMARY KEY (promotion_id, customer_id)
);
CREATE INDEX idx_promotion_customers_customer ON promotion_customers (customer_id);

-- Codes are stored in upper case.
CREATE TABLE promotion_vouchers (
    id           uuid        PRIMARY KEY,
    promotion_id uuid        NOT NULL REFERENCES promotions (id) ON DELETE CASCADE,
    code         text        NOT NULL UNIQUE CHECK (code = upper(code)),
    usage_limit  int         CHECK (usage_limit > 0),
    used         int         NOT NULL DEFAULT 0 CHECK (used >= 0),
    is_active    boolean     NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_promotion_vouchers_promotion ON promotion_vouchers (promotion_id, created_at, id);

CREATE TABLE promotion_customer_usage (
    promotion_id uuid NOT NULL REFERENCES promotions (id) ON DELETE CASCADE,
    customer_id  uuid NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    used         int  NOT NULL CHECK (used >= 0),
    PRIMARY KEY (promotion_id, customer_id)
);

-- Codes a shopper typed to keep.
CREATE TABLE customer_vouchers (
    customer_id uuid        NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    voucher_id  uuid        NOT NULL REFERENCES promotion_vouchers (id) ON DELETE CASCADE,
    saved_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, voucher_id)
);

-- What an order got, copied so later edits do not change it. A shipping
-- discount is already taken off orders.shipping_cost; discount is part of
-- orders.discount. released_at: the order fell through and gave its use back.
CREATE TABLE order_promotions (
    id                uuid          PRIMARY KEY,
    order_id          uuid          NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    promotion_id      uuid          NOT NULL REFERENCES promotions (id),
    voucher_id        uuid          REFERENCES promotion_vouchers (id),
    name              text          NOT NULL,
    code              text          NOT NULL DEFAULT '',
    discount          numeric(18,2) NOT NULL DEFAULT 0 CHECK (discount >= 0),
    shipping_discount numeric(18,2) NOT NULL DEFAULT 0 CHECK (shipping_discount >= 0),
    released_at       timestamptz,
    created_at        timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_order_promotions UNIQUE (order_id, promotion_id)
);
CREATE INDEX idx_order_promotions_promotion ON order_promotions (promotion_id, created_at DESC, id DESC);
CREATE INDEX idx_order_promotions_voucher ON order_promotions (voucher_id) WHERE voucher_id IS NOT NULL;

-- Each item's share of the goods discount, for reports by product.
CREATE TABLE order_item_discounts (
    order_item_id      uuid          NOT NULL REFERENCES order_items (id) ON DELETE CASCADE,
    order_promotion_id uuid          NOT NULL REFERENCES order_promotions (id) ON DELETE CASCADE,
    amount             numeric(18,2) NOT NULL CHECK (amount > 0),
    PRIMARY KEY (order_item_id, order_promotion_id)
);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS order_item_discounts;
DROP TABLE IF EXISTS order_promotions;
DROP TABLE IF EXISTS customer_vouchers;
DROP TABLE IF EXISTS promotion_customer_usage;
DROP TABLE IF EXISTS promotion_vouchers;
DROP TABLE IF EXISTS promotion_customers;
DROP TABLE IF EXISTS promotion_products;
DROP TABLE IF EXISTS promotion_categories;
DROP TABLE IF EXISTS promotions;
`)
		},
	}
}
