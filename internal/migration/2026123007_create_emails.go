package migration

import "database/sql"

// emailsMigration creates the email queue and the links customers get by
// email (RFC 0020).
func emailsMigration() Migration {
	return Migration{
		Version:     "2026123007",
		Description: "create emails, customer links and order locales",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- A link emailed to a customer: it proves they read that address. The link
-- itself is signed, so this table alone opens nothing.
CREATE TABLE customer_links (
    id          uuid        PRIMARY KEY,
    customer_id uuid        NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    purpose     text        NOT NULL CHECK (purpose IN ('verify_email', 'reset_password')),
    email       text        NOT NULL,
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_customer_links_open ON customer_links (customer_id, purpose) WHERE used_at IS NULL;

-- The language an order was placed in; no row means the default one.
CREATE TABLE order_locales (
    order_id uuid PRIMARY KEY REFERENCES orders (id) ON DELETE CASCADE,
    locale   text NOT NULL CHECK (locale <> '')
);

-- Emails to send. One is written in the transaction it tells about, and sent
-- later: its text is made from the data at that time.
CREATE TABLE emails (
    id          uuid        PRIMARY KEY,
    kind        text        NOT NULL CHECK (kind <> ''),
    order_id    uuid        REFERENCES orders (id) ON DELETE CASCADE,
    customer_id uuid        REFERENCES customers (id) ON DELETE CASCADE,
    link_id     uuid        REFERENCES customer_links (id) ON DELETE CASCADE,
    to_email    text        NOT NULL CHECK (to_email <> ''),
    locale      text        NOT NULL CHECK (locale <> ''),
    -- What only that moment knew: a refused cancellation's answer, an amount.
    detail      text        NOT NULL DEFAULT '',
    status      text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'failed', 'skipped')),
    attempts    integer     NOT NULL DEFAULT 0,
    next_try_at timestamptz NOT NULL,
    sent_at     timestamptz,
    error       text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'sent') = (sent_at IS NOT NULL))
);
CREATE INDEX idx_emails_pending ON emails (next_try_at) WHERE status = 'pending';
CREATE INDEX idx_emails_failed ON emails (id DESC) WHERE status = 'failed';
-- The log is searched by the start of an address or an order number.
CREATE INDEX idx_emails_to ON emails (lower(to_email) text_pattern_ops);
CREATE INDEX idx_emails_order ON emails (order_id) WHERE order_id IS NOT NULL;
CREATE INDEX idx_orders_order_no_prefix ON orders (order_no text_pattern_ops);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `DROP INDEX IF EXISTS idx_orders_order_no_prefix;
DROP TABLE IF EXISTS emails, order_locales, customer_links;`)
		},
	}
}
