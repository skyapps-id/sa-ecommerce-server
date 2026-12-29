package migration

import "database/sql"

// financeMigration completes RFC 0012: cash transactions and expense
// categories (§3–4), payment channels and gateway payouts (§5), order refunds
// (§6) and bank reconciliation (§7).
func financeMigration() Migration {
	return Migration{
		Version:     "2026122905",
		Description: "create cash transactions, payouts, refunds and bank reconciliations",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Expense categories (RFC 0012 §4). system_key names the ones the server books to.
CREATE TABLE expense_categories (
    id         uuid        PRIMARY KEY,
    name       text        NOT NULL,
    system_key text        UNIQUE,
    sort_order integer     NOT NULL DEFAULT 1000,
    is_active  boolean     NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_expense_categories_name ON expense_categories (lower(name));
INSERT INTO expense_categories (id, name, system_key, sort_order) VALUES
    (gen_random_uuid(), 'Biaya Payment Gateway (MDR)', 'gateway_fee', 10),
    (gen_random_uuid(), 'Ongkos Kirim ke Kurir', 'courier', 20),
    (gen_random_uuid(), 'Iklan & Promosi', 'ads', 30),
    (gen_random_uuid(), 'Gaji & Upah', 'salary', 40),
    (gen_random_uuid(), 'Sewa', 'rent', 50),
    (gen_random_uuid(), 'Listrik, Air & Internet', 'utilities', 60),
    (gen_random_uuid(), 'Kemasan', 'packaging', 70),
    (gen_random_uuid(), 'Transportasi', 'transport', 80),
    (gen_random_uuid(), 'Biaya Bank & Admin', 'bank_fee', 90),
    (gen_random_uuid(), 'Pajak & Retribusi', 'tax', 100),
    (gen_random_uuid(), 'Lain-lain', 'other', 110);

-- Cash transactions (RFC 0012 §3): posted when saved, voided to correct.
CREATE TABLE cash_transactions (
    id                  uuid          PRIMARY KEY,
    client_id           text          NOT NULL UNIQUE,
    number              text          NOT NULL UNIQUE,
    type                text          NOT NULL CHECK (type IN ('expense','other_income','transfer','capital_in',
                                          'owner_draw','adjustment')),
    business_date       date          NOT NULL,
    cash_account_id     uuid          NOT NULL REFERENCES cash_accounts (id),
    to_cash_account_id  uuid          REFERENCES cash_accounts (id),
    expense_category_id uuid          REFERENCES expense_categories (id),
    amount              numeric(18,2) NOT NULL,
    counted_balance     numeric(18,2),
    payee               text          NOT NULL DEFAULT '',
    description         text          NOT NULL DEFAULT '',
    status              text          NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','voided')),
    void_reason         text          NOT NULL DEFAULT '',
    created_by          uuid          REFERENCES admins (id),
    voided_by           uuid          REFERENCES admins (id),
    voided_at           timestamptz,
    created_at          timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_cash_transactions_amount CHECK (CASE WHEN type = 'adjustment' THEN amount <> 0 ELSE amount > 0 END),
    CONSTRAINT ck_cash_transactions_counted CHECK ((type = 'adjustment') = (counted_balance IS NOT NULL)),
    CONSTRAINT ck_cash_transactions_category CHECK ((type = 'expense') = (expense_category_id IS NOT NULL)),
    CONSTRAINT ck_cash_transactions_to CHECK ((type = 'transfer') = (to_cash_account_id IS NOT NULL)
        AND to_cash_account_id IS DISTINCT FROM cash_account_id)
);
CREATE INDEX idx_cash_transactions_list ON cash_transactions (created_at DESC, id DESC);
CREATE INDEX idx_cash_transactions_date ON cash_transactions (business_date, type);

-- Payment channels (RFC 0012 §5): how each gateway method's money reaches the
-- cash book. Added by themselves the first time a method is used.
CREATE TABLE payment_channels (
    id                uuid          PRIMARY KEY,
    provider          text          NOT NULL,
    method            text          NOT NULL DEFAULT '',
    label             text          NOT NULL,
    requires_clearing boolean       NOT NULL DEFAULT true,
    mdr_percent       numeric(5,2)  NOT NULL DEFAULT 0 CHECK (mdr_percent BETWEEN 0 AND 100),
    mdr_flat          numeric(18,2) NOT NULL DEFAULT 0 CHECK (mdr_flat >= 0),
    cash_account_id   uuid          REFERENCES cash_accounts (id),
    created_at        timestamptz   NOT NULL DEFAULT now(),
    updated_at        timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_payment_channels UNIQUE (provider, method),
    CONSTRAINT ck_payment_channels_account CHECK (requires_clearing OR cash_account_id IS NOT NULL)
);

-- Payouts (RFC 0012 §5): money the gateway sent to an account, less its fee.
CREATE TABLE clearing_settlements (
    id               uuid          PRIMARY KEY,
    client_id        text          NOT NULL UNIQUE,
    number           text          NOT NULL UNIQUE,
    provider         text          NOT NULL,
    received_date    date          NOT NULL,
    cash_account_id  uuid          NOT NULL REFERENCES cash_accounts (id),
    gross_amount     numeric(18,2) NOT NULL CHECK (gross_amount > 0),
    fee_amount       numeric(18,2) NOT NULL CHECK (fee_amount >= 0),
    fee_expected     numeric(18,2) NOT NULL DEFAULT 0,
    net_amount       numeric(18,2) NOT NULL,
    item_count       integer       NOT NULL,
    reference_no     text          NOT NULL DEFAULT '',
    notes            text          NOT NULL DEFAULT '',
    status           text          NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','cancelled')),
    cancelled_reason text          NOT NULL DEFAULT '',
    cancelled_by     uuid          REFERENCES admins (id),
    cancelled_at     timestamptz,
    created_by       uuid          REFERENCES admins (id),
    created_at       timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_clearing_settlements_net CHECK (fee_amount <= gross_amount AND net_amount = gross_amount - fee_amount)
);
CREATE INDEX idx_clearing_settlements_list ON clearing_settlements (received_date DESC, created_at DESC);

-- paid_date is the business date (WIB) the shopper paid. requires_clearing is
-- the channel's rule at that moment, so changing it later moves nothing.
ALTER TABLE payments
    ADD COLUMN channel_id             uuid    REFERENCES payment_channels (id),
    ADD COLUMN paid_date              date,
    ADD COLUMN requires_clearing      boolean NOT NULL DEFAULT false,
    ADD COLUMN clearing_settlement_id uuid    REFERENCES clearing_settlements (id);
CREATE INDEX idx_payments_uncleared ON payments (channel_id, paid_date)
    WHERE requires_clearing AND clearing_settlement_id IS NULL;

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

-- Bank reconciliation (RFC 0012 §7). A ledger entry belongs to at most one.
CREATE TABLE bank_reconciliations (
    id                uuid          PRIMARY KEY,
    number            text          NOT NULL UNIQUE,
    cash_account_id   uuid          NOT NULL REFERENCES cash_accounts (id),
    statement_date    date          NOT NULL,
    opening_date      date,
    opening_balance   numeric(18,2) NOT NULL DEFAULT 0,
    statement_balance numeric(18,2) NOT NULL,
    status            text          NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','completed')),
    notes             text          NOT NULL DEFAULT '',
    created_by        uuid          REFERENCES admins (id),
    completed_by      uuid          REFERENCES admins (id),
    completed_at      timestamptz,
    created_at        timestamptz   NOT NULL DEFAULT now(),
    updated_at        timestamptz   NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_bank_reconciliations_draft ON bank_reconciliations (cash_account_id) WHERE status = 'draft';
CREATE INDEX idx_bank_reconciliations_account ON bank_reconciliations (cash_account_id, statement_date DESC);

ALTER TABLE cash_account_entries ADD COLUMN reconciliation_id uuid REFERENCES bank_reconciliations (id);
CREATE INDEX idx_cash_account_entries_reconciliation ON cash_account_entries (reconciliation_id)
    WHERE reconciliation_id IS NOT NULL;
CREATE INDEX idx_cash_account_entries_unticked ON cash_account_entries (cash_account_id, business_date)
    WHERE reconciliation_id IS NULL;

INSERT INTO document_number_configs (doc_type, prefix) VALUES
    ('CASH_TX', 'KB'),
    ('CLEARING_SETTLEMENT', 'PC'),
    ('BANK_RECONCILIATION', 'REK');

-- Orders paid before this: their money waits for a payout too.
INSERT INTO payment_channels (id, provider, method, label)
SELECT gen_random_uuid(), provider, method,
       COALESCE(NULLIF(regexp_replace(replace(method, '_', ' '), '^' || provider || ' ', '', 'i'), ''), 'Lainnya')
           || ' (' || initcap(provider) || ')'
FROM (SELECT DISTINCT provider, COALESCE(method, '') AS method FROM payments WHERE status = 'paid') x;
UPDATE payments p
SET channel_id = c.id, requires_clearing = true, paid_date = (p.paid_at AT TIME ZONE 'Asia/Jakarta')::date
FROM payment_channels c
WHERE p.status = 'paid' AND c.provider = p.provider AND c.method = COALESCE(p.method, '');
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DELETE FROM document_sequences WHERE doc_type IN ('CASH_TX','CLEARING_SETTLEMENT','BANK_RECONCILIATION');
DELETE FROM document_number_configs WHERE doc_type IN ('CASH_TX','CLEARING_SETTLEMENT','BANK_RECONCILIATION');
ALTER TABLE cash_account_entries DROP COLUMN IF EXISTS reconciliation_id;
DROP TABLE IF EXISTS bank_reconciliations;
DROP TABLE IF EXISTS clearing_settlement_lines;
DROP TABLE IF EXISTS order_refunds;
ALTER TABLE payments DROP COLUMN IF EXISTS clearing_settlement_id, DROP COLUMN IF EXISTS requires_clearing,
    DROP COLUMN IF EXISTS paid_date, DROP COLUMN IF EXISTS channel_id;
DROP TABLE IF EXISTS clearing_settlements;
DROP TABLE IF EXISTS payment_channels;
DROP TABLE IF EXISTS cash_transactions;
DROP TABLE IF EXISTS expense_categories;
`)
		},
	}
}
