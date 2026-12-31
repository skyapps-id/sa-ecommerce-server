package migration

import "database/sql"

// financeMigration creates the cash book (RFC 0012): accounts and their ledger,
// bank reconciliation, cash transactions, payment channels and gateway payouts.
// The items of a payout are in ordersMigration, as they point at payments.
func financeMigration() Migration {
	return Migration{
		Version:     "2026122902",
		Description: "create cash accounts, transactions, payment channels and payouts",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Cash & bank accounts (RFC 0012 §1). The balance is kept by the cash
-- engine; every change is one cash_account_entries row.
CREATE TABLE cash_accounts (
    id             uuid          PRIMARY KEY,
    -- NULL belongs to the company: a bank account every branch shares.
    branch_id      uuid          REFERENCES branches (id),
    code           text          NOT NULL,
    name           text          NOT NULL,
    type           text          NOT NULL CHECK (type IN ('cash','bank','ewallet')),
    bank_name      text          NOT NULL DEFAULT '',
    account_number text          NOT NULL DEFAULT '',
    account_holder text          NOT NULL DEFAULT '',
    balance        numeric(18,2) NOT NULL DEFAULT 0,
    is_active      boolean       NOT NULL DEFAULT true,
    is_system      boolean       NOT NULL DEFAULT false,
    created_at     timestamptz   NOT NULL DEFAULT now(),
    updated_at     timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_cash_accounts_cash_balance CHECK (type <> 'cash' OR balance >= 0)
);
CREATE UNIQUE INDEX uq_cash_accounts_code ON cash_accounts (upper(code));
-- Every branch has one cash account of its own that cannot be switched off;
-- the next branches get theirs when they are created.
CREATE UNIQUE INDEX uq_cash_accounts_system ON cash_accounts (branch_id) WHERE is_system;

INSERT INTO cash_accounts (id, branch_id, code, name, type, is_system)
SELECT gen_random_uuid(), id, 'KAS', 'Kas Toko', 'cash', true FROM branches WHERE is_hq;

-- Money of a branch's account is that branch's. From a shared account the
-- document may still name the branch it was for.
CREATE FUNCTION branch_from_cash_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT COALESCE(a.branch_id, NEW.branch_id) INTO NEW.branch_id FROM cash_accounts a WHERE a.id = NEW.cash_account_id;
    RETURN NEW;
END $$;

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

-- Cash ledger (RFC 0012 §2): rows are never changed; corrections are new rows.
CREATE TABLE cash_account_entries (
    id                uuid          PRIMARY KEY,
    cash_account_id   uuid          NOT NULL REFERENCES cash_accounts (id),
    entry_type        text          NOT NULL CHECK (entry_type IN ('opening','sales_settlement','customer_refund',
                        'supplier_payment','supplier_refund','expense','other_income','capital_in','owner_draw',
                        'transfer_out','transfer_in','account_out','account_in','adjustment','reversal')),
    amount            numeric(18,2) NOT NULL CHECK (amount <> 0),
    balance_after     numeric(18,2) NOT NULL,
    reference_type    text          NOT NULL DEFAULT '',
    reference_id      uuid,
    reference_number  text          NOT NULL DEFAULT '',
    occurred_at       timestamptz   NOT NULL,
    business_date     date          NOT NULL,
    user_id           uuid          REFERENCES admins (id),
    reconciliation_id uuid          REFERENCES bank_reconciliations (id),
    notes             text          NOT NULL DEFAULT ''
);
CREATE INDEX idx_cash_account_entries_account ON cash_account_entries (cash_account_id, occurred_at DESC, id DESC);
CREATE INDEX idx_cash_account_entries_reference ON cash_account_entries (reference_type, reference_id);
CREATE INDEX idx_cash_account_entries_date ON cash_account_entries (business_date);
CREATE INDEX idx_cash_account_entries_reconciliation ON cash_account_entries (reconciliation_id)
    WHERE reconciliation_id IS NOT NULL;
CREATE INDEX idx_cash_account_entries_unticked ON cash_account_entries (cash_account_id, business_date)
    WHERE reconciliation_id IS NULL;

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
                                          'owner_draw','account_out','account_in','adjustment')),
    business_date       date          NOT NULL,
    branch_id           uuid          REFERENCES branches (id),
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
CREATE TRIGGER trg_cash_transactions_branch BEFORE INSERT ON cash_transactions
    FOR EACH ROW EXECUTE FUNCTION branch_from_cash_account();
CREATE INDEX idx_cash_transactions_branch ON cash_transactions (branch_id, created_at DESC, id DESC);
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
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS clearing_settlements;
DROP TABLE IF EXISTS payment_channels;
DROP TABLE IF EXISTS cash_transactions;
DROP TABLE IF EXISTS expense_categories;
DROP TABLE IF EXISTS cash_account_entries;
DROP TABLE IF EXISTS bank_reconciliations;
DROP TABLE IF EXISTS cash_accounts;
DROP FUNCTION IF EXISTS branch_from_cash_account();
`)
		},
	}
}
