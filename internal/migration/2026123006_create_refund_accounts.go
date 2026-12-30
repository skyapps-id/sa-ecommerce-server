package migration

import "database/sql"

// refundAccountsMigration creates the bank accounts refunds go to (RFC 0019),
// and lets the admin hear about new orders.
func refundAccountsMigration() Migration {
	return Migration{
		Version:     "2026123006",
		Description: "create customer bank accounts and order refund accounts",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE customer_bank_accounts (
    id             uuid        PRIMARY KEY,
    customer_id    uuid        NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    bank_code      text        NOT NULL CHECK (bank_code <> ''),
    bank_name      text        NOT NULL CHECK (bank_name <> ''),
    account_number text        NOT NULL CHECK (account_number ~ '^[0-9]{6,20}$'),
    account_holder text        NOT NULL CHECK (account_holder <> ''),
    is_default     boolean     NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (customer_id, bank_code, account_number)
);
CREATE UNIQUE INDEX uq_customer_bank_accounts_default ON customer_bank_accounts (customer_id) WHERE is_default;

-- Where an order's refund goes: a copy, so editing the saved account does not
-- change what was agreed.
CREATE TABLE order_refund_accounts (
    order_id       uuid        PRIMARY KEY REFERENCES orders (id) ON DELETE CASCADE,
    bank_code      text        NOT NULL,
    bank_name      text        NOT NULL,
    account_number text        NOT NULL CHECK (account_number ~ '^[0-9]{6,20}$'),
    account_holder text        NOT NULL CHECK (account_holder <> ''),
    -- The transfer failed: the shopper has to give another account.
    reject_reason  text        NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_order_refunds_created ON order_refunds (created_at DESC, id DESC);

CREATE TRIGGER trg_order_refund_accounts_event AFTER INSERT OR UPDATE ON order_refund_accounts
    FOR EACH ROW EXECUTE FUNCTION notify_order_event();
CREATE TRIGGER trg_orders_event_ins AFTER INSERT ON orders
    FOR EACH ROW EXECUTE FUNCTION notify_order_event();
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TRIGGER IF EXISTS trg_orders_event_ins ON orders;
DROP INDEX IF EXISTS idx_order_refunds_created;
DROP TABLE IF EXISTS order_refund_accounts, customer_bank_accounts;
`)
		},
	}
}
