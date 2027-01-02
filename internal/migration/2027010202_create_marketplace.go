package migration

import "database/sql"

// marketplaceMigration creates the shops the store has on a marketplace, what
// they list and what they sell (RFC 0031).
func marketplaceMigration() Migration {
	return Migration{
		Version:     "2027010202",
		Description: "create marketplace shops, listings and orders",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE marketplace_shops (
    id                 uuid        PRIMARY KEY,
    platform           text        NOT NULL CHECK (platform IN ('shopee')),
    -- mode is the side of the platform the shop is on: a simulated one never mixes with a real one.
    mode               text        NOT NULL CHECK (mode IN ('simulator','sandbox','production')),
    external_id        text        NOT NULL,
    name               text        NOT NULL DEFAULT '',
    status             text        NOT NULL CHECK (status IN ('connected','expired','disconnected')),
    -- Encrypted with SETTINGS_SECRET.
    access_token       text        NOT NULL DEFAULT '',
    refresh_token      text        NOT NULL DEFAULT '',
    access_expires_at  timestamptz,
    -- The goods it sells come from here; the money is held in cash_account_id until it is withdrawn.
    warehouse_id       uuid        NOT NULL REFERENCES warehouses (id),
    branch_id          uuid        NOT NULL REFERENCES branches (id),
    cash_account_id    uuid        NOT NULL REFERENCES cash_accounts (id),
    -- Where withdrawals arrive; NULL leaves them for staff to book.
    bank_account_id    uuid        REFERENCES cash_accounts (id),
    push_stock         boolean     NOT NULL DEFAULT false,
    -- stock_buffer pieces of each variant are kept off the marketplace.
    stock_buffer       integer     NOT NULL DEFAULT 0 CHECK (stock_buffer BETWEEN 0 AND 1000),
    -- Orders shipped before it was connected are not ours to book.
    connected_at       timestamptz NOT NULL,
    orders_synced_at   timestamptz,
    orders_checked_at  timestamptz,
    products_synced_at timestamptz,
    -- The seller's balance at the marketplace, as last read there.
    wallet_balance     numeric(18,2),
    wallet_balance_at  timestamptz,
    wallet_synced_at   timestamptz,
    wallet_checked_at  timestamptz,
    wallet_error       text        NOT NULL DEFAULT '',
    products_wanted    boolean     NOT NULL DEFAULT true,
    last_error         text        NOT NULL DEFAULT '',
    last_error_at      timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_marketplace_shops UNIQUE (platform, mode, external_id),
    CONSTRAINT ck_marketplace_shops_bank CHECK (bank_account_id IS DISTINCT FROM cash_account_id)
);
CREATE TRIGGER trg_marketplace_shops_branch BEFORE INSERT OR UPDATE OF warehouse_id ON marketplace_shops
    FOR EACH ROW EXECUTE FUNCTION branch_from_warehouse();

-- One row per variation; model_id is 0 for an item without any.
CREATE TABLE marketplace_listings (
    id             uuid          PRIMARY KEY,
    shop_id        uuid          NOT NULL REFERENCES marketplace_shops (id),
    item_id        text          NOT NULL,
    model_id       text          NOT NULL DEFAULT '0',
    name           text          NOT NULL DEFAULT '',
    variation      text          NOT NULL DEFAULT '',
    sku            text          NOT NULL DEFAULT '',
    image_url      text          NOT NULL DEFAULT '',
    status         text          NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive','deleted')),
    price          numeric(18,2) NOT NULL DEFAULT 0,
    variant_id     uuid          REFERENCES product_variants (id) ON DELETE SET NULL,
    -- manual: staff decided, also that it is no product of ours; the SKU no longer does.
    match          text          NOT NULL DEFAULT 'auto' CHECK (match IN ('auto','manual')),
    -- stock is what the marketplace has, as last read or sent; NULL sends it again.
    stock          integer,
    stock_error    text          NOT NULL DEFAULT '',
    stock_retry_at timestamptz,
    created_at     timestamptz   NOT NULL DEFAULT now(),
    updated_at     timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_marketplace_listings UNIQUE (shop_id, item_id, model_id)
);
CREATE INDEX idx_marketplace_listings_variant ON marketplace_listings (variant_id) WHERE variant_id IS NOT NULL;

CREATE TABLE marketplace_orders (
    id               uuid          PRIMARY KEY,
    shop_id          uuid          NOT NULL REFERENCES marketplace_shops (id),
    number           text          NOT NULL,
    branch_id        uuid          NOT NULL REFERENCES branches (id),
    warehouse_id     uuid          NOT NULL REFERENCES warehouses (id),
    cash_account_id  uuid          NOT NULL REFERENCES cash_accounts (id),
    status           text          NOT NULL CHECK (status IN ('unpaid','to_ship','packed','shipped','delivered','completed','cancelled')),
    cancel_requested boolean       NOT NULL DEFAULT false,
    return_requested boolean       NOT NULL DEFAULT false,
    -- What keeps it from moving stock: a line that is no product yet, too little stock, goods in the marketplace's own warehouse.
    hold             text          NOT NULL DEFAULT '' CHECK (hold IN ('','unmapped','stock','external')),
    hold_note        text          NOT NULL DEFAULT '',
    stock_state      text          NOT NULL DEFAULT 'none' CHECK (stock_state IN ('none','reserved','issued')),
    buyer            text          NOT NULL DEFAULT '',
    recipient        text          NOT NULL DEFAULT '',
    city             text          NOT NULL DEFAULT '',
    is_cod           boolean       NOT NULL DEFAULT false,
    carrier          text          NOT NULL DEFAULT '',
    tracking_no      text          NOT NULL DEFAULT '',
    cancel_reason    text          NOT NULL DEFAULT '',
    -- total is the goods less the seller's own discount: what the marketplace owes before its fees.
    goods_amount     numeric(18,2) NOT NULL CHECK (goods_amount >= 0),
    discount_amount  numeric(18,2) NOT NULL DEFAULT 0 CHECK (discount_amount >= 0),
    total_amount     numeric(18,2) NOT NULL,
    cogs_amount      numeric(18,2) NOT NULL DEFAULT 0,
    -- The settlement: total = payout + fee + tax + voucher + refund. A fee below 0 is a subsidy.
    payout_amount    numeric(18,2),
    fee_amount       numeric(18,2) NOT NULL DEFAULT 0,
    tax_amount       numeric(18,2) NOT NULL DEFAULT 0 CHECK (tax_amount >= 0),
    voucher_amount   numeric(18,2) NOT NULL DEFAULT 0 CHECK (voucher_amount >= 0),
    refund_amount    numeric(18,2) NOT NULL DEFAULT 0 CHECK (refund_amount >= 0),
    -- Parts of fee_amount with an expense category of their own.
    affiliate_amount numeric(18,2) NOT NULL DEFAULT 0,
    shipping_amount  numeric(18,2) NOT NULL DEFAULT 0,
    ads_amount       numeric(18,2) NOT NULL DEFAULT 0,
    fee_details      jsonb         NOT NULL DEFAULT '{}',
    -- goods_open: money went back to the buyer, and nobody said yet where the goods are.
    goods_open       boolean       NOT NULL DEFAULT false,
    ordered_at       timestamptz   NOT NULL,
    paid_at          timestamptz,
    completed_at     timestamptz,
    cancelled_at     timestamptz,
    -- booked_at is when the goods left the stock: the sale.
    booked_at        timestamptz,
    settled_at       timestamptz,
    external_updated_at timestamptz,
    created_at       timestamptz   NOT NULL DEFAULT now(),
    updated_at       timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_marketplace_orders UNIQUE (shop_id, number),
    CONSTRAINT ck_marketplace_orders_total CHECK (total_amount = goods_amount - discount_amount AND total_amount >= 0),
    CONSTRAINT ck_marketplace_orders_booked CHECK ((stock_state = 'issued') = (booked_at IS NOT NULL)),
    CONSTRAINT ck_marketplace_orders_settled CHECK (CASE WHEN settled_at IS NULL THEN payout_amount IS NULL
        ELSE booked_at IS NOT NULL AND total_amount = payout_amount + fee_amount + tax_amount + voucher_amount + refund_amount END)
);
CREATE INDEX idx_marketplace_orders_list ON marketplace_orders (ordered_at DESC);
CREATE INDEX idx_marketplace_orders_booked ON marketplace_orders (booked_at) WHERE booked_at IS NOT NULL;
CREATE INDEX idx_marketplace_orders_settled ON marketplace_orders (settled_at) WHERE settled_at IS NOT NULL;
CREATE INDEX idx_marketplace_orders_hold ON marketplace_orders (updated_at) WHERE hold <> '';

CREATE TABLE marketplace_order_lines (
    id              uuid          PRIMARY KEY,
    order_id        uuid          NOT NULL REFERENCES marketplace_orders (id) ON DELETE CASCADE,
    line_number     smallint      NOT NULL,
    listing_id      uuid          NOT NULL REFERENCES marketplace_listings (id),
    variant_id      uuid          REFERENCES product_variants (id),
    -- As they were on the order.
    name            text          NOT NULL DEFAULT '',
    variation       text          NOT NULL DEFAULT '',
    sku             text          NOT NULL DEFAULT '',
    qty             integer       NOT NULL CHECK (qty > 0),
    unit_price      numeric(18,2) NOT NULL CHECK (unit_price >= 0),
    line_amount     numeric(18,2) NOT NULL CHECK (line_amount >= 0),
    cogs_amount     numeric(18,2) NOT NULL DEFAULT 0,
    returned_qty    integer       NOT NULL DEFAULT 0,
    CONSTRAINT uq_marketplace_order_lines UNIQUE (order_id, line_number),
    CONSTRAINT ck_marketplace_order_lines_returned CHECK (returned_qty BETWEEN 0 AND qty)
);
CREATE INDEX idx_marketplace_order_lines_variant ON marketplace_order_lines (variant_id);
CREATE INDEX idx_marketplace_order_lines_listing ON marketplace_order_lines (listing_id);

-- What an order not shipped yet holds.
CREATE TABLE marketplace_allocations (
    id           uuid          PRIMARY KEY,
    line_id      uuid          NOT NULL REFERENCES marketplace_order_lines (id) ON DELETE CASCADE,
    variant_id   uuid          NOT NULL REFERENCES product_variants (id),
    warehouse_id uuid          NOT NULL REFERENCES warehouses (id),
    batch_id     uuid          REFERENCES stock_batches (id),
    qty_base     numeric(14,3) NOT NULL CHECK (qty_base > 0)
);
CREATE INDEX idx_marketplace_allocations_line ON marketplace_allocations (line_id);

-- Goods of a cancelled or refunded order that came back, or never will. The
-- money is in the order's settlement.
CREATE TABLE marketplace_returns (
    id                 uuid          PRIMARY KEY,
    client_id          text          NOT NULL UNIQUE,
    order_id           uuid          NOT NULL REFERENCES marketplace_orders (id),
    branch_id          uuid          NOT NULL REFERENCES branches (id),
    business_date      date          NOT NULL,
    cogs_amount        numeric(18,2) NOT NULL DEFAULT 0,
    written_off_amount numeric(18,2) NOT NULL DEFAULT 0,
    note               text          NOT NULL DEFAULT '',
    created_by         uuid          REFERENCES admins (id),
    created_at         timestamptz   NOT NULL DEFAULT now()
);
CREATE INDEX idx_marketplace_returns_order ON marketplace_returns (order_id);
CREATE INDEX idx_marketplace_returns_created ON marketplace_returns (created_at);

CREATE TABLE marketplace_return_lines (
    id          uuid          PRIMARY KEY,
    return_id   uuid          NOT NULL REFERENCES marketplace_returns (id) ON DELETE CASCADE,
    line_id     uuid          NOT NULL REFERENCES marketplace_order_lines (id),
    qty         integer       NOT NULL CHECK (qty > 0),
    restock     boolean       NOT NULL,
    cogs_amount numeric(18,2) NOT NULL DEFAULT 0
);
CREATE INDEX idx_marketplace_return_lines_return ON marketplace_return_lines (return_id);

CREATE TABLE marketplace_order_events (
    id       bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id uuid        NOT NULL REFERENCES marketplace_orders (id) ON DELETE CASCADE,
    at       timestamptz NOT NULL DEFAULT now(),
    event    text        NOT NULL,
    note     text        NOT NULL DEFAULT '',
    admin_id uuid        REFERENCES admins (id)
);
CREATE INDEX idx_marketplace_order_events_order ON marketplace_order_events (order_id, id);

-- What moved the seller's balance at the marketplace. An entry is booked as a
-- cash transaction; one that an order's settlement has is matched.
CREATE TABLE marketplace_wallet_entries (
    id                  uuid          PRIMARY KEY,
    shop_id             uuid          NOT NULL REFERENCES marketplace_shops (id),
    external_id         text          NOT NULL,
    type                text          NOT NULL,
    kind                text          NOT NULL CHECK (kind IN ('order','ads','affiliate','adjustment','withdrawal','withdrawal_cancelled','other')),
    amount              numeric(18,2) NOT NULL CHECK (amount <> 0),
    occurred_at         timestamptz   NOT NULL,
    order_number        text          NOT NULL DEFAULT '',
    withdrawal_id       text          NOT NULL DEFAULT '',
    note                text          NOT NULL DEFAULT '',
    state               text          NOT NULL DEFAULT 'open' CHECK (state IN ('open','booked','matched','ignored')),
    -- Why it could not be booked by itself.
    problem             text          NOT NULL DEFAULT '',
    cash_transaction_id uuid          REFERENCES cash_transactions (id),
    created_at          timestamptz   NOT NULL DEFAULT now(),
    updated_at          timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_marketplace_wallet_entries UNIQUE (shop_id, type, external_id),
    CONSTRAINT ck_marketplace_wallet_entries_booked CHECK (state <> 'booked' OR cash_transaction_id IS NOT NULL)
);
CREATE INDEX idx_marketplace_wallet_entries_list ON marketplace_wallet_entries (occurred_at DESC, id DESC);
CREATE INDEX idx_marketplace_wallet_entries_open ON marketplace_wallet_entries (shop_id) WHERE state = 'open';
CREATE INDEX idx_marketplace_wallet_entries_tx ON marketplace_wallet_entries (cash_transaction_id) WHERE cash_transaction_id IS NOT NULL;

-- Orders to read again from the marketplace. A push only says which; the order
-- is always read whole, so late or repeated ones do no harm.
CREATE TABLE marketplace_jobs (
    shop_id  uuid        NOT NULL REFERENCES marketplace_shops (id) ON DELETE CASCADE,
    number   text        NOT NULL,
    -- version moves when it is asked for again while being read.
    version  integer     NOT NULL DEFAULT 1,
    run_at   timestamptz NOT NULL DEFAULT now(),
    attempts integer     NOT NULL DEFAULT 0,
    error    text        NOT NULL DEFAULT '',
    PRIMARY KEY (shop_id, number)
);
CREATE INDEX idx_marketplace_jobs_due ON marketplace_jobs (run_at);

INSERT INTO ledger_accounts (code, name, name_en, type, system_key)
SELECT CASE WHEN EXISTS (SELECT 1 FROM ledger_accounts a WHERE a.code = x.code) THEN x.code || '.1' ELSE x.code END, x.name, x.name_en, x.type, x.key
FROM (VALUES ('1-1203', 'Piutang Marketplace', 'Marketplace Receivables', 'receivable', 'marketplace_receivable'),
             ('1-1404', 'PPh Dibayar di Muka', 'Prepaid Income Tax', 'other_asset', 'prepaid_income_tax')) AS x (code, name, name_en, type, key);
INSERT INTO expense_categories (id, name, system_key, sort_order)
SELECT gen_random_uuid(), CASE WHEN EXISTS (SELECT 1 FROM expense_categories c WHERE lower(c.name) = lower(x.name))
       THEN x.name || ' (Otomatis)' ELSE x.name END, x.key, x.sort
FROM (VALUES ('Biaya Admin Marketplace', 'marketplace_fee', 15), ('Komisi Afiliasi Marketplace', 'marketplace_affiliate', 16),
             ('Ongkir Marketplace Ditanggung Toko', 'marketplace_shipping', 17)) AS x (name, key, sort);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS marketplace_wallet_entries, marketplace_jobs, marketplace_order_events, marketplace_return_lines, marketplace_returns,
    marketplace_allocations, marketplace_order_lines, marketplace_orders, marketplace_listings, marketplace_shops;
DELETE FROM ledger_accounts a WHERE system_key IN ('marketplace_receivable', 'prepaid_income_tax')
   AND NOT EXISTS (SELECT 1 FROM ledger_lines l WHERE l.account_id = a.id);
UPDATE ledger_accounts SET system_key = NULL WHERE system_key IN ('marketplace_receivable', 'prepaid_income_tax');
DELETE FROM ledger_links k USING expense_categories c WHERE k.kind = 'expense_category' AND k.ref_id = c.id AND c.system_key LIKE 'marketplace!_%' ESCAPE '!';
DELETE FROM expense_categories c WHERE system_key LIKE 'marketplace!_%' ESCAPE '!'
   AND NOT EXISTS (SELECT 1 FROM cash_transactions t WHERE t.expense_category_id = c.id);
UPDATE expense_categories SET system_key = NULL WHERE system_key LIKE 'marketplace!_%' ESCAPE '!';
`)
		},
	}
}
