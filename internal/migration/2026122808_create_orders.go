package migration

import "database/sql"

func ordersMigration() Migration {
	return Migration{
		Version:     "2026122808",
		Description: "create orders, order_items, order_status_histories, payments, payment_notifications",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Orders (RFC 0004 §4). Items copy the product as sold; the address is a
-- snapshot (NULL for pick-up at the store). A guest opens the order with a
-- token derived from the order id with a server secret, so none is stored.
CREATE TABLE orders (
    id                uuid          PRIMARY KEY,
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
    total             numeric(18,2) NOT NULL,
    total_weight_gram int           NOT NULL,
    note              text          NOT NULL DEFAULT '',
    idempotency_key   text          NOT NULL UNIQUE,
    needs_refund      boolean       NOT NULL DEFAULT false,
    expires_at        timestamptz   NOT NULL,
    paid_at           timestamptz,
    cancelled_at      timestamptz,
    created_at        timestamptz   NOT NULL DEFAULT now(),
    updated_at        timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_orders_amounts CHECK (subtotal >= 0 AND shipping_cost >= 0 AND discount >= 0
        AND total = subtotal + shipping_cost - discount)
);
CREATE INDEX idx_orders_customer ON orders (customer_id, created_at DESC) WHERE customer_id IS NOT NULL;
-- The expiry worker scans pending orders only.
CREATE INDEX idx_orders_pending_expiry ON orders (expires_at) WHERE status = 'PENDING_PAYMENT';
CREATE INDEX idx_orders_status_created ON orders (status, created_at DESC);

-- Variants and products that were sold cannot be deleted (RESTRICT): archive them.
CREATE TABLE order_items (
    id            uuid          PRIMARY KEY,
    order_id      uuid          NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    product_id    uuid          NOT NULL REFERENCES products (id) ON DELETE RESTRICT,
    variant_id    uuid          NOT NULL REFERENCES product_variants (id) ON DELETE RESTRICT,
    product_name  text          NOT NULL,
    product_slug  text          NOT NULL,
    variant_label text          NOT NULL DEFAULT '',
    sku           text          NOT NULL,
    image_url     text,
    price         numeric(18,2) NOT NULL CHECK (price >= 0),
    quantity      int           NOT NULL CHECK (quantity BETWEEN 1 AND 99),
    weight_gram   int           NOT NULL,
    line_total    numeric(18,2) NOT NULL
);
CREATE INDEX idx_order_items_order ON order_items (order_id);
CREATE INDEX idx_order_items_variant ON order_items (variant_id);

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

-- One row per attempt to pay. The provider is any payment gateway adapter
-- ('sandbox', 'doku', ...); invoice_no is what the provider knows it by.
CREATE TABLE payments (
    id           uuid          PRIMARY KEY,
    order_id     uuid          NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    provider     text          NOT NULL,
    invoice_no   text          NOT NULL,
    provider_ref text,
    method       text,
    amount       numeric(18,2) NOT NULL,
    status       text          NOT NULL,
    redirect_url text          NOT NULL DEFAULT '',
    expires_at   timestamptz   NOT NULL,
    paid_at      timestamptz,
    created_at   timestamptz   NOT NULL DEFAULT now(),
    updated_at   timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_payments_invoice UNIQUE (provider, invoice_no)
);
CREATE INDEX idx_payments_order ON payments (order_id, created_at DESC);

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
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS payment_notifications;
DROP TABLE IF EXISTS payments;
DROP TABLE IF EXISTS order_status_histories;
DROP TABLE IF EXISTS order_items;
DROP TABLE IF EXISTS orders;
`)
		},
	}
}
