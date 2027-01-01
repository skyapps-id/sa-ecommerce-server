package migration

import "database/sql"

func ordersMigration() Migration {
	return Migration{
		Version:     "2026122903",
		Description: "create checkouts, orders, shipments, payments, refunds and payout items",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- One checkout is one bill (RFC 0027 §3). Its goods may ship from several
-- branches: each of those is an order of its own.
CREATE TABLE checkouts (
    id              uuid          PRIMARY KEY,
    customer_id     uuid          REFERENCES customers (id) ON DELETE SET NULL,
    idempotency_key text          NOT NULL UNIQUE,
    total           numeric(18,2) NOT NULL CHECK (total >= 0),
    expires_at      timestamptz   NOT NULL,
    created_at      timestamptz   NOT NULL DEFAULT now()
);

-- Orders (RFC 0004 §4). Items copy the product as sold; the address is a
-- snapshot (NULL for pick-up at the store). A guest opens the order with a
-- token derived from the order id with a server secret, so none is stored.
CREATE TABLE orders (
    id                uuid          PRIMARY KEY,
    checkout_id       uuid          NOT NULL REFERENCES checkouts (id) ON DELETE CASCADE,
    branch_id         uuid          NOT NULL REFERENCES branches (id),
    order_no          text          NOT NULL UNIQUE,
    customer_id       uuid          REFERENCES customers (id) ON DELETE SET NULL,
    status            text          NOT NULL,
    contact_name      text          NOT NULL,
    email             text          NOT NULL,
    phone             text          NOT NULL,
    shipping_address  jsonb,
    courier_code      text          NOT NULL,
    courier_name      text          NOT NULL,
    courier_service   text          NOT NULL,
    service_name      text          NOT NULL,
    shipping_etd      text          NOT NULL DEFAULT '',
    subtotal          numeric(18,2) NOT NULL,
    shipping_cost     numeric(18,2) NOT NULL,
    discount          numeric(18,2) NOT NULL DEFAULT 0,
    -- Part of discount: what a bank transfer leaves off so its amount is the
    -- only one like it (RFC 0030).
    unique_code       numeric(18,2) NOT NULL DEFAULT 0,
    total             numeric(18,2) NOT NULL,
    total_weight_gram int           NOT NULL,
    note              text          NOT NULL DEFAULT '',
    needs_refund      boolean       NOT NULL DEFAULT false,
    expires_at        timestamptz   NOT NULL,
    paid_at           timestamptz,
    -- When each step of fulfilment happened; delivered_at is also when a
    -- pick-up order was collected.
    processing_at     timestamptz,
    shipped_at        timestamptz,
    delivered_at      timestamptz,
    completed_at      timestamptz,
    cancelled_at      timestamptz,
    cancel_reason     text          NOT NULL DEFAULT '',
    created_at        timestamptz   NOT NULL DEFAULT now(),
    updated_at        timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_orders_amounts CHECK (subtotal >= 0 AND shipping_cost >= 0 AND discount >= 0
        AND total = subtotal + shipping_cost - discount),
    CONSTRAINT ck_orders_unique_code CHECK (unique_code >= 0 AND unique_code <= discount)
);
CREATE INDEX idx_orders_checkout ON orders (checkout_id);
CREATE INDEX idx_orders_branch_created ON orders (branch_id, created_at DESC, id DESC);
CREATE INDEX idx_orders_branch_paid_at ON orders (branch_id, paid_at) WHERE paid_at IS NOT NULL;
CREATE INDEX idx_orders_customer ON orders (customer_id, created_at DESC) WHERE customer_id IS NOT NULL;
-- The expiry worker scans pending orders only.
CREATE INDEX idx_orders_pending_expiry ON orders (expires_at) WHERE status = 'PENDING_PAYMENT';
CREATE INDEX idx_orders_status_created ON orders (status, created_at DESC);
-- The list is newest first; with several statuses the index above cannot return it in order.
CREATE INDEX idx_orders_created ON orders (created_at DESC, id DESC);
-- The auto-complete worker scans delivered orders only.
CREATE INDEX idx_orders_delivered ON orders (delivered_at) WHERE status = 'DELIVERED';
-- The admin "needs refund" list.
CREATE INDEX idx_orders_needs_refund ON orders (created_at DESC) WHERE needs_refund;
-- Reports by period (RFC 0014).
CREATE INDEX idx_orders_paid_at ON orders (paid_at) WHERE paid_at IS NOT NULL;
CREATE INDEX idx_orders_paid_cancelled ON orders (cancelled_at) WHERE paid_at IS NOT NULL AND cancelled_at IS NOT NULL;

-- Variants and products that were sold cannot be deleted (RESTRICT): archive them.
CREATE TABLE order_items (
    id                 uuid          PRIMARY KEY,
    order_id           uuid          NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    product_id         uuid          NOT NULL REFERENCES products (id) ON DELETE RESTRICT,
    variant_id         uuid          NOT NULL REFERENCES product_variants (id) ON DELETE RESTRICT,
    product_name       text          NOT NULL,
    product_slug       text          NOT NULL,
    variant_label      text          NOT NULL DEFAULT '',
    sku                text          NOT NULL,
    image_url          text,
    price              numeric(18,2) NOT NULL CHECK (price >= 0),
    quantity           int           NOT NULL CHECK (quantity BETWEEN 1 AND 99),
    weight_gram        int           NOT NULL,
    line_total         numeric(18,2) NOT NULL,
    cogs_amount        numeric(18,2),
    -- The offer the item was sold under: quota goes back through it, and the
    -- per-customer limit counts it. An item with nothing sold may be removed from
    -- its session even after orders that expired: the link is then cleared.
    flash_sale_item_id uuid          REFERENCES flash_sale_items (id) ON DELETE SET NULL
);
CREATE INDEX idx_order_items_order ON order_items (order_id);
CREATE INDEX idx_order_items_variant ON order_items (variant_id);
CREATE INDEX idx_order_items_flash ON order_items (flash_sale_item_id) WHERE flash_sale_item_id IS NOT NULL;

-- The stock cells each item holds until it is paid (RFC 0010 §7).
CREATE TABLE order_item_allocations (
    id            uuid          PRIMARY KEY,
    order_item_id uuid          NOT NULL REFERENCES order_items (id) ON DELETE CASCADE,
    variant_id    uuid          NOT NULL REFERENCES product_variants (id),
    warehouse_id  uuid          NOT NULL REFERENCES warehouses (id),
    batch_id      uuid          REFERENCES stock_batches (id),
    qty_base      numeric(14,3) NOT NULL CHECK (qty_base > 0)
);
CREATE INDEX idx_order_item_allocations_item ON order_item_allocations (order_item_id);
CREATE INDEX idx_order_item_allocations_warehouse ON order_item_allocations (warehouse_id);

CREATE TABLE order_status_histories (
    id          uuid        PRIMARY KEY,
    order_id    uuid        NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    from_status text,
    to_status   text        NOT NULL,
    actor       text        NOT NULL,
    actor_id    uuid,
    note        text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_order_status_histories_order ON order_status_histories (order_id, created_at);

-- One shipment per order (RFC 0004 §6): the courier that carries it and its
-- tracking number, typed by the admin. The store's own courier may have none.
CREATE TABLE shipments (
    id           uuid        PRIMARY KEY,
    order_id     uuid        NOT NULL UNIQUE REFERENCES orders (id) ON DELETE CASCADE,
    courier_code text        NOT NULL,
    courier_name text        NOT NULL,
    service_name text        NOT NULL DEFAULT '',
    tracking_no  text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_shipments_tracking ON shipments (tracking_no) WHERE tracking_no <> '';

-- One row per attempt to pay. The provider is any payment gateway adapter
-- ('sandbox', 'doku', ...); invoice_no is what the provider knows it by.
CREATE TABLE payments (
    id                     uuid          PRIMARY KEY,
    checkout_id            uuid          NOT NULL REFERENCES checkouts (id) ON DELETE CASCADE,
    provider               text          NOT NULL,
    invoice_no             text          NOT NULL,
    provider_ref           text,
    method                 text,
    amount                 numeric(18,2) NOT NULL,
    status                 text          NOT NULL,
    redirect_url           text          NOT NULL DEFAULT '',
    expires_at             timestamptz   NOT NULL,
    paid_at                timestamptz,
    created_at             timestamptz   NOT NULL DEFAULT now(),
    updated_at             timestamptz   NOT NULL DEFAULT now(),
    -- paid_date is the business date (WIB) the shopper paid. requires_clearing is
    -- the channel's rule at that moment, so changing it later moves nothing.
    channel_id             uuid          REFERENCES payment_channels (id),
    paid_date              date,
    requires_clearing      boolean       NOT NULL DEFAULT false,
    clearing_settlement_id uuid          REFERENCES clearing_settlements (id),
    CONSTRAINT uq_payments_invoice UNIQUE (provider, invoice_no)
);
CREATE INDEX idx_payments_uncleared ON payments (channel_id, paid_date)
    WHERE requires_clearing AND clearing_settlement_id IS NULL;
CREATE INDEX idx_payments_paid_date ON payments (paid_date) WHERE status = 'paid';
CREATE INDEX idx_payments_checkout ON payments (checkout_id, created_at DESC);

-- What each order's part of a payment is. An order that costs nothing has none.
CREATE TABLE payment_orders (
    payment_id uuid          NOT NULL REFERENCES payments (id) ON DELETE CASCADE,
    order_id   uuid          NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    amount     numeric(18,2) NOT NULL CHECK (amount > 0),
    PRIMARY KEY (payment_id, order_id)
);
CREATE INDEX idx_payment_orders_order ON payment_orders (order_id);

-- Every callback is kept as received, before it is trusted.
CREATE TABLE payment_notifications (
    id              uuid        PRIMARY KEY,
    provider        text        NOT NULL,
    invoice_no      text        NOT NULL DEFAULT '',
    payload         jsonb       NOT NULL,
    signature_valid boolean     NOT NULL,
    processed_at    timestamptz,
    error           text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_payment_notifications_invoice ON payment_notifications (provider, invoice_no);

-- Refunds of orders (RFC 0012 §6): from an account, or taken off a later payout.
CREATE TABLE order_refunds (
    id                     uuid          PRIMARY KEY,
    order_id               uuid          NOT NULL REFERENCES orders (id),
    payment_id             uuid          NOT NULL REFERENCES payments (id),
    channel_id             uuid          REFERENCES payment_channels (id),
    via                    text          NOT NULL CHECK (via IN ('account','gateway')),
    amount                 numeric(18,2) NOT NULL CHECK (amount > 0),
    cash_account_id        uuid          REFERENCES cash_accounts (id),
    refund_date            date          NOT NULL,
    clearing_settlement_id uuid          REFERENCES clearing_settlements (id),
    note                   text          NOT NULL DEFAULT '',
    created_by             uuid          REFERENCES admins (id),
    created_at             timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_order_refunds_via CHECK (CASE WHEN via = 'account' THEN cash_account_id IS NOT NULL
        ELSE cash_account_id IS NULL AND channel_id IS NOT NULL END)
);
CREATE INDEX idx_order_refunds_order ON order_refunds (order_id);
CREATE INDEX idx_order_refunds_date ON order_refunds (refund_date);
CREATE INDEX idx_order_refunds_uncleared ON order_refunds (channel_id, refund_date)
    WHERE via = 'gateway' AND clearing_settlement_id IS NULL;

-- A copy of the paid-out items: they stay readable after a payout is cancelled.
CREATE TABLE clearing_settlement_lines (
    id              uuid          PRIMARY KEY,
    settlement_id   uuid          NOT NULL REFERENCES clearing_settlements (id),
    payment_id      uuid          REFERENCES payments (id),
    order_refund_id uuid          REFERENCES order_refunds (id),
    channel_id      uuid          NOT NULL REFERENCES payment_channels (id),
    order_no        text          NOT NULL,
    item_date       date          NOT NULL,
    amount          numeric(18,2) NOT NULL,
    CONSTRAINT ck_clearing_settlement_lines_item CHECK ((payment_id IS NULL) <> (order_refund_id IS NULL))
);
CREATE INDEX idx_clearing_settlement_lines ON clearing_settlement_lines (settlement_id, item_date, order_no);

-- What a payout pays for each branch: its orders' part of the payments, less its refunds.
CREATE VIEW clearing_shares AS
SELECT l.settlement_id, o.branch_id, sum(COALESCE(p.amount, l.amount)) AS amount
FROM clearing_settlement_lines l
LEFT JOIN payment_orders p ON p.payment_id = l.payment_id
LEFT JOIN order_refunds r ON r.id = l.order_refund_id
JOIN orders o ON o.id = COALESCE(p.order_id, r.order_id)
GROUP BY l.settlement_id, o.branch_id;

-- A payout's fee by the branches whose orders it pays for, in proportion to
-- their amounts and in whole rupiah; the last one takes what is left.
CREATE VIEW clearing_fees AS
SELECT s.id AS settlement_id, s.received_date, s.status, b.branch_id, COALESCE(b.amount, s.fee_amount) AS amount
FROM clearing_settlements s
LEFT JOIN LATERAL (
    SELECT x.branch_id,
           CASE WHEN x.upto = x.total THEN s.fee_amount ELSE LEAST(round(s.fee_amount * x.upto / x.total), s.fee_amount) END
           - LEAST(round(s.fee_amount * (x.upto - x.part) / x.total), s.fee_amount) AS amount
    FROM (SELECT o.branch_id, sum(p.amount) AS part, sum(sum(p.amount)) OVER (ORDER BY o.branch_id) AS upto,
                 sum(sum(p.amount)) OVER () AS total
          FROM clearing_settlement_lines l
          JOIN payment_orders p ON p.payment_id = l.payment_id
          JOIN orders o ON o.id = p.order_id
          WHERE l.settlement_id = s.id AND p.amount > 0
          GROUP BY o.branch_id) x
) b ON true
WHERE s.fee_amount > 0;
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP VIEW IF EXISTS clearing_fees;
DROP VIEW IF EXISTS clearing_shares;
DROP TABLE IF EXISTS clearing_settlement_lines;
DROP TABLE IF EXISTS order_refunds;
DROP TABLE IF EXISTS payment_notifications;
DROP TABLE IF EXISTS payment_orders;
DROP TABLE IF EXISTS payments;
DROP TABLE IF EXISTS shipments;
DROP TABLE IF EXISTS order_status_histories;
DROP TABLE IF EXISTS order_item_allocations;
DROP TABLE IF EXISTS order_items;
DROP TABLE IF EXISTS orders;
DROP TABLE IF EXISTS checkouts;
`)
		},
	}
}
