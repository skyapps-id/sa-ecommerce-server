package migration

import "database/sql"

func bankTransfersMigration() Migration {
	return Migration{
		Version:     "2027010201",
		Description: "create bank transfers",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- A payment the shopper sends to the store's own bank account (RFC 0030). The
-- account is a copy: what the shopper was told stays true after it is edited.
-- amount is what was asked: unique among the transfers an account waits for, so
-- it finds the order in the bank statement. order_id is the order whose total
-- carries the unique code.
CREATE TABLE bank_transfers (
    payment_id      uuid          PRIMARY KEY REFERENCES payments (id) ON DELETE CASCADE,
    order_id        uuid          NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    cash_account_id uuid          NOT NULL REFERENCES cash_accounts (id),
    bank_name       text          NOT NULL,
    account_number  text          NOT NULL,
    account_holder  text          NOT NULL,
    unique_code     int           NOT NULL CHECK (unique_code BETWEEN 100 AND 999),
    amount          numeric(18,2) NOT NULL CHECK (amount > 0),
    status          text          NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting','submitted','rejected','received')),
    sender_name     text          NOT NULL DEFAULT '',
    submitted_at    timestamptz,
    reject_reason   text          NOT NULL DEFAULT '',
    received_amount numeric(18,2) CHECK (received_amount > 0),
    decided_by      uuid          REFERENCES admins (id),
    decided_at      timestamptz,
    created_at      timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_bank_transfers_submitted CHECK (status <> 'submitted' OR submitted_at IS NOT NULL),
    CONSTRAINT ck_bank_transfers_received CHECK ((status = 'received') = (received_amount IS NOT NULL))
);
CREATE INDEX idx_bank_transfers_amount ON bank_transfers (amount, cash_account_id);
CREATE INDEX idx_bank_transfers_order ON bank_transfers (order_id);
-- The admin's "to check" list.
CREATE INDEX idx_bank_transfers_submitted ON bank_transfers (submitted_at) WHERE status = 'submitted';

-- The shopper's photo of the transfer. It shows bank details, so it is kept
-- here and not with the public images; only staff can open it.
CREATE TABLE transfer_proofs (
    payment_id   uuid        PRIMARY KEY REFERENCES bank_transfers (payment_id) ON DELETE CASCADE,
    content_type text        NOT NULL CHECK (content_type IN ('image/jpeg','image/png','image/webp')),
    image        bytea       NOT NULL CHECK (octet_length(image) BETWEEN 1 AND 5242880),
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE FUNCTION notify_bank_transfer_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('order_events', order_id::text) FROM payment_orders WHERE payment_id = NEW.payment_id;
    RETURN NULL;
END $$;
CREATE TRIGGER trg_bank_transfers_event AFTER UPDATE ON bank_transfers
    FOR EACH ROW EXECUTE FUNCTION notify_bank_transfer_event();
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS transfer_proofs;
DROP TABLE IF EXISTS bank_transfers;
DROP FUNCTION IF EXISTS notify_bank_transfer_event();
`)
		},
	}
}
