package migration

import "database/sql"

// purchasingMigration creates purchasing (RFC 0011): suppliers, purchases,
// supplier payments and purchase returns.
func purchasingMigration() Migration {
	return Migration{
		Version:     "2026122904",
		Description: "create suppliers, purchases, supplier payments and returns",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Suppliers (RFC 0011 §1).
CREATE TABLE suppliers (
    id                uuid        PRIMARY KEY,
    code              text        NOT NULL,
    name              text        NOT NULL,
    contact_name      text        NOT NULL DEFAULT '',
    phone             text        NOT NULL DEFAULT '',
    email             text        NOT NULL DEFAULT '',
    address           text        NOT NULL DEFAULT '',
    tax_id            text        NOT NULL DEFAULT '',
    payment_term_days integer     NOT NULL DEFAULT 0 CHECK (payment_term_days BETWEEN 0 AND 365),
    bank_name         text        NOT NULL DEFAULT '',
    bank_account_no   text        NOT NULL DEFAULT '',
    bank_account_name text        NOT NULL DEFAULT '',
    notes             text        NOT NULL DEFAULT '',
    is_active         boolean     NOT NULL DEFAULT true,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_suppliers_code ON suppliers (upper(code));
CREATE INDEX idx_suppliers_name ON suppliers (lower(name));

-- Purchases (RFC 0011 §2–5): posting receives the stock at the computed cost.
CREATE TABLE purchases (
    id                  uuid          PRIMARY KEY,
    number              text          UNIQUE,
    supplier_id         uuid          REFERENCES suppliers (id),
    supplier_invoice_no text          NOT NULL DEFAULT '',
    warehouse_id        uuid          NOT NULL REFERENCES warehouses (id),
    branch_id           uuid          NOT NULL REFERENCES branches (id),
    business_date       date          NOT NULL,
    status              text          NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled','voided')),
    discount_kind       text          NOT NULL DEFAULT 'amount' CHECK (discount_kind IN ('amount','percent')),
    discount_value      numeric(18,2) NOT NULL DEFAULT 0 CHECK (discount_value >= 0),
    shipping_amount     numeric(18,2) NOT NULL DEFAULT 0 CHECK (shipping_amount >= 0),
    tax_mode            text          NOT NULL DEFAULT 'none' CHECK (tax_mode IN ('none','included','excluded')),
    tax_enabled         boolean       NOT NULL DEFAULT false,
    tax_invoice_amount  numeric(18,2) CHECK (tax_invoice_amount IS NULL OR tax_invoice_amount >= 0),
    tax_adjustment      numeric(18,2) NOT NULL DEFAULT 0,
    subtotal_amount     numeric(18,2) NOT NULL DEFAULT 0,
    discount_amount     numeric(18,2) NOT NULL DEFAULT 0,
    tax_amount          numeric(18,2) NOT NULL DEFAULT 0,
    total_amount        numeric(18,2) NOT NULL DEFAULT 0,
    payment_type        text          NOT NULL CHECK (payment_type IN ('cash','credit')),
    cash_account_id     uuid          REFERENCES cash_accounts (id),
    due_date            date,
    paid_amount         numeric(18,2) NOT NULL DEFAULT 0 CHECK (paid_amount >= 0),
    notes               text          NOT NULL DEFAULT '',
    created_by          uuid          REFERENCES admins (id),
    posted_by           uuid          REFERENCES admins (id),
    posted_at           timestamptz,
    voided_by           uuid          REFERENCES admins (id),
    voided_at           timestamptz,
    void_reason         text          NOT NULL DEFAULT '',
    created_at          timestamptz   NOT NULL DEFAULT now(),
    updated_at          timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_purchases_credit_supplier CHECK (payment_type <> 'credit' OR supplier_id IS NOT NULL),
    CONSTRAINT ck_purchases_paid CHECK (paid_amount <= total_amount)
);
CREATE TRIGGER trg_purchases_branch BEFORE INSERT OR UPDATE OF warehouse_id ON purchases
    FOR EACH ROW EXECUTE FUNCTION branch_from_warehouse();
CREATE INDEX idx_purchases_branch ON purchases (branch_id, created_at DESC);
CREATE INDEX idx_purchases_list ON purchases (created_at DESC);
CREATE INDEX idx_purchases_posted_date ON purchases (business_date) WHERE status = 'posted';
CREATE INDEX idx_purchases_supplier ON purchases (supplier_id, business_date);
CREATE INDEX idx_purchases_open ON purchases (supplier_id, due_date)
    WHERE status = 'posted' AND paid_amount < total_amount;

CREATE TABLE purchase_lines (
    id              uuid          PRIMARY KEY,
    purchase_id     uuid          NOT NULL REFERENCES purchases (id) ON DELETE CASCADE,
    line_number     smallint      NOT NULL,
    variant_id      uuid          NOT NULL REFERENCES product_variants (id),
    uom_id          uuid          NOT NULL REFERENCES units_of_measure (id),
    factor          numeric(18,6) NOT NULL CHECK (factor > 0),
    qty             numeric(14,3) NOT NULL CHECK (qty > 0),
    bonus_qty       numeric(14,3) NOT NULL DEFAULT 0 CHECK (bonus_qty >= 0),
    unit_price      numeric(18,2) NOT NULL CHECK (unit_price >= 0),
    discount_kind   text          NOT NULL DEFAULT 'amount' CHECK (discount_kind IN ('amount','percent')),
    discount_value  numeric(18,2) NOT NULL DEFAULT 0 CHECK (discount_value >= 0),
    tax_rate        numeric(5,2)  NOT NULL DEFAULT 0 CHECK (tax_rate BETWEEN 0 AND 100),
    line_amount     numeric(18,2) NOT NULL DEFAULT 0,
    tax_amount      numeric(18,2) NOT NULL DEFAULT 0,
    shipping_amount numeric(18,2) NOT NULL DEFAULT 0,
    batch_code      text          NOT NULL DEFAULT '',
    expiry_date     date,
    batch_id        uuid          REFERENCES stock_batches (id),
    unit_cost_base  numeric(18,4) NOT NULL DEFAULT 0,
    CONSTRAINT uq_purchase_lines UNIQUE (purchase_id, line_number)
);
CREATE INDEX idx_purchase_lines_variant ON purchase_lines (variant_id);

-- Supplier payments (RFC 0011 §6): posted when saved, voided to correct.
CREATE TABLE supplier_payments (
    id              uuid          PRIMARY KEY,
    client_id       text          NOT NULL UNIQUE,
    number          text          NOT NULL UNIQUE,
    supplier_id     uuid          REFERENCES suppliers (id),
    branch_id       uuid          REFERENCES branches (id),
    business_date   date          NOT NULL,
    method          text          NOT NULL CHECK (method IN ('cash','transfer','other','return')),
    reference       text          NOT NULL DEFAULT '',
    amount          numeric(18,2) NOT NULL CHECK (amount > 0),
    cash_account_id uuid          REFERENCES cash_accounts (id),
    status          text          NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','voided')),
    notes           text          NOT NULL DEFAULT '',
    void_reason     text          NOT NULL DEFAULT '',
    created_by      uuid          REFERENCES admins (id),
    voided_by       uuid          REFERENCES admins (id),
    voided_at       timestamptz,
    created_at      timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_supplier_payments_account CHECK ((method = 'return') = (cash_account_id IS NULL))
);
CREATE TRIGGER trg_supplier_payments_branch BEFORE INSERT ON supplier_payments
    FOR EACH ROW WHEN (NEW.cash_account_id IS NOT NULL) EXECUTE FUNCTION branch_from_cash_account();
CREATE INDEX idx_supplier_payments_branch ON supplier_payments (branch_id, created_at DESC);
CREATE INDEX idx_supplier_payments_list ON supplier_payments (created_at DESC);
CREATE INDEX idx_supplier_payments_supplier ON supplier_payments (supplier_id, business_date);

CREATE TABLE supplier_payment_allocations (
    supplier_payment_id uuid          NOT NULL REFERENCES supplier_payments (id),
    purchase_id         uuid          NOT NULL REFERENCES purchases (id),
    amount              numeric(18,2) NOT NULL CHECK (amount > 0),
    PRIMARY KEY (supplier_payment_id, purchase_id)
);
CREATE INDEX idx_supplier_payment_allocations_purchase ON supplier_payment_allocations (purchase_id);

-- Purchase returns (RFC 0011 §7).
CREATE TABLE purchase_returns (
    id                     uuid          PRIMARY KEY,
    number                 text          UNIQUE,
    supplier_id            uuid          NOT NULL REFERENCES suppliers (id),
    warehouse_id           uuid          NOT NULL REFERENCES warehouses (id),
    branch_id              uuid          NOT NULL REFERENCES branches (id),
    purchase_id            uuid          REFERENCES purchases (id),
    business_date          date          NOT NULL,
    settlement             text          NOT NULL CHECK (settlement IN ('reduce_debt','cash_refund','replacement')),
    refund_cash_account_id uuid          REFERENCES cash_accounts (id),
    total_amount           numeric(18,2) NOT NULL DEFAULT 0,
    cogs_amount            numeric(18,2) NOT NULL DEFAULT 0,
    status                 text          NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
    supplier_payment_id    uuid          REFERENCES supplier_payments (id),
    notes                  text          NOT NULL DEFAULT '',
    created_by             uuid          REFERENCES admins (id),
    posted_by              uuid          REFERENCES admins (id),
    posted_at              timestamptz,
    created_at             timestamptz   NOT NULL DEFAULT now(),
    updated_at             timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_purchase_returns_refund CHECK ((settlement = 'cash_refund') = (refund_cash_account_id IS NOT NULL))
);
CREATE TRIGGER trg_purchase_returns_branch BEFORE INSERT OR UPDATE OF warehouse_id ON purchase_returns
    FOR EACH ROW EXECUTE FUNCTION branch_from_warehouse();
CREATE INDEX idx_purchase_returns_branch ON purchase_returns (branch_id, created_at DESC);
CREATE INDEX idx_purchase_returns_list ON purchase_returns (created_at DESC);
CREATE INDEX idx_purchase_returns_posted_date ON purchase_returns (business_date) WHERE status = 'posted';

CREATE TABLE purchase_return_lines (
    id                 uuid          PRIMARY KEY,
    purchase_return_id uuid          NOT NULL REFERENCES purchase_returns (id) ON DELETE CASCADE,
    line_number        smallint      NOT NULL,
    variant_id         uuid          NOT NULL REFERENCES product_variants (id),
    batch_id           uuid          REFERENCES stock_batches (id),
    uom_id             uuid          NOT NULL REFERENCES units_of_measure (id),
    factor             numeric(18,6) NOT NULL CHECK (factor > 0),
    qty                numeric(14,3) NOT NULL CHECK (qty > 0),
    unit_value         numeric(18,2) NOT NULL CHECK (unit_value >= 0),
    line_amount        numeric(18,2) NOT NULL DEFAULT 0,
    unit_cost_base     numeric(18,4),
    CONSTRAINT uq_purchase_return_lines UNIQUE (purchase_return_id, line_number)
);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS purchase_return_lines;
DROP TABLE IF EXISTS purchase_returns;
DROP TABLE IF EXISTS supplier_payment_allocations;
DROP TABLE IF EXISTS supplier_payments;
DROP TABLE IF EXISTS purchase_lines;
DROP TABLE IF EXISTS purchases;
DROP TABLE IF EXISTS suppliers;
`)
		},
	}
}
