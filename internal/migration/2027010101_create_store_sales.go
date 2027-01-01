package migration

import "database/sql"

// storeSalesMigration creates sales made in a store and their returns (RFC 0029).
func storeSalesMigration() Migration {
	return Migration{
		Version:     "2027010101",
		Description: "create store sales and their returns",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Posting issues the stock and takes the money at once, or leaves what was not
-- paid down as the customer's debt.
CREATE TABLE store_sales (
    id                   uuid          PRIMARY KEY,
    number               text          UNIQUE,
    warehouse_id         uuid          NOT NULL REFERENCES warehouses (id),
    branch_id            uuid          NOT NULL REFERENCES branches (id),
    business_date        date          NOT NULL,
    -- sold_at is the business date at the time of day it was posted.
    sold_at              timestamptz,
    status               text          NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled','voided')),
    customer_id          uuid          REFERENCES customers (id),
    -- As they were at the sale.
    buyer_name           text          NOT NULL DEFAULT '',
    buyer_phone          text          NOT NULL DEFAULT '',
    discount_kind        text          NOT NULL DEFAULT 'amount' CHECK (discount_kind IN ('amount','percent')),
    discount_value       numeric(18,2) NOT NULL DEFAULT 0 CHECK (discount_value >= 0),
    -- goods_amount is before any discount; discount_amount is the lines' and the sale's.
    goods_amount         numeric(18,2) NOT NULL DEFAULT 0,
    discount_amount      numeric(18,2) NOT NULL DEFAULT 0,
    total_amount         numeric(18,2) NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
    cogs_amount          numeric(18,2) NOT NULL DEFAULT 0,
    returned_amount      numeric(18,2) NOT NULL DEFAULT 0 CHECK (returned_amount >= 0),
    payment_method       text          NOT NULL CHECK (payment_method IN ('cash','transfer','qris','credit')),
    -- A credit sale has an account only for its down payment.
    cash_account_id      uuid          REFERENCES cash_accounts (id),
    -- received_amount is the cash handed over; the rest is change.
    received_amount      numeric(18,2) CHECK (received_amount >= 0),
    due_date             date,
    down_amount          numeric(18,2) NOT NULL DEFAULT 0 CHECK (down_amount >= 0),
    -- owed_amount is what the customer still has to pay now: 0 until it is posted.
    owed_amount          numeric(18,2) NOT NULL DEFAULT 0,
    notes                text          NOT NULL DEFAULT '',
    created_by           uuid          REFERENCES admins (id),
    posted_by            uuid          REFERENCES admins (id),
    posted_at            timestamptz,
    voided_by            uuid          REFERENCES admins (id),
    voided_at            timestamptz,
    void_reason          text          NOT NULL DEFAULT '',
    created_at           timestamptz   NOT NULL DEFAULT now(),
    updated_at           timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_store_sales_returned CHECK (returned_amount <= total_amount),
    CONSTRAINT ck_store_sales_credit CHECK (CASE WHEN payment_method = 'credit'
        THEN customer_id IS NOT NULL AND due_date >= business_date AND (down_amount = 0 OR cash_account_id IS NOT NULL)
        ELSE cash_account_id IS NOT NULL AND due_date IS NULL AND down_amount = 0 AND owed_amount = 0 END),
    CONSTRAINT ck_store_sales_owed CHECK (owed_amount BETWEEN 0 AND total_amount AND (status = 'posted' OR owed_amount = 0)),
    CONSTRAINT ck_store_sales_posted CHECK (status NOT IN ('posted','voided') OR number IS NOT NULL AND sold_at IS NOT NULL)
);
CREATE TRIGGER trg_store_sales_branch BEFORE INSERT OR UPDATE OF warehouse_id ON store_sales
    FOR EACH ROW EXECUTE FUNCTION branch_from_warehouse();
CREATE INDEX idx_store_sales_list ON store_sales (created_at DESC);
CREATE INDEX idx_store_sales_branch ON store_sales (branch_id, created_at DESC);
CREATE INDEX idx_store_sales_sold ON store_sales (sold_at) WHERE status = 'posted';
CREATE INDEX idx_store_sales_voided ON store_sales (voided_at) WHERE status = 'voided';
CREATE INDEX idx_store_sales_owed ON store_sales (customer_id, due_date) WHERE owed_amount > 0;
CREATE INDEX idx_store_sales_customer ON store_sales (customer_id) WHERE customer_id IS NOT NULL;

CREATE TABLE store_sale_lines (
    id              uuid          PRIMARY KEY,
    store_sale_id   uuid          NOT NULL REFERENCES store_sales (id) ON DELETE CASCADE,
    line_number     smallint      NOT NULL,
    variant_id      uuid          NOT NULL REFERENCES product_variants (id),
    uom_id          uuid          NOT NULL REFERENCES units_of_measure (id),
    factor          numeric(18,6) NOT NULL CHECK (factor > 0),
    qty             numeric(14,3) NOT NULL CHECK (qty > 0),
    unit_price      numeric(18,2) NOT NULL CHECK (unit_price >= 0),
    discount_kind   text          NOT NULL DEFAULT 'amount' CHECK (discount_kind IN ('amount','percent')),
    discount_value  numeric(18,2) NOT NULL DEFAULT 0 CHECK (discount_value >= 0),
    -- net_amount is after the line's discount, line_amount also after its share of the sale's.
    net_amount      numeric(18,2) NOT NULL DEFAULT 0,
    line_amount     numeric(18,2) NOT NULL DEFAULT 0,
    cogs_amount     numeric(18,2) NOT NULL DEFAULT 0,
    returned_qty    numeric(14,3) NOT NULL DEFAULT 0,
    returned_amount numeric(18,2) NOT NULL DEFAULT 0,
    CONSTRAINT uq_store_sale_lines UNIQUE (store_sale_id, line_number),
    CONSTRAINT ck_store_sale_lines_returned CHECK (returned_qty BETWEEN 0 AND qty AND returned_amount BETWEEN 0 AND line_amount)
);
CREATE INDEX idx_store_sale_lines_variant ON store_sale_lines (variant_id);

-- Goods brought back, posted when saved. A return first takes off what is still
-- owed (debt_amount); only the rest is paid out.
CREATE TABLE store_sale_returns (
    id                 uuid          PRIMARY KEY,
    client_id          text          NOT NULL UNIQUE,
    number             text          NOT NULL UNIQUE,
    store_sale_id      uuid          NOT NULL REFERENCES store_sales (id),
    warehouse_id       uuid          NOT NULL REFERENCES warehouses (id),
    branch_id          uuid          NOT NULL REFERENCES branches (id),
    business_date      date          NOT NULL,
    cash_account_id    uuid          REFERENCES cash_accounts (id),
    total_amount       numeric(18,2) NOT NULL CHECK (total_amount >= 0),
    debt_amount        numeric(18,2) NOT NULL DEFAULT 0 CHECK (debt_amount BETWEEN 0 AND total_amount),
    -- cogs_amount is what the goods cost; written_off_amount the part not fit to sell again.
    cogs_amount        numeric(18,2) NOT NULL DEFAULT 0,
    written_off_amount numeric(18,2) NOT NULL DEFAULT 0,
    reason             text          NOT NULL,
    created_by         uuid          REFERENCES admins (id),
    created_at         timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT ck_store_sale_returns_cash CHECK (debt_amount = total_amount OR cash_account_id IS NOT NULL)
);
CREATE TRIGGER trg_store_sale_returns_branch BEFORE INSERT ON store_sale_returns
    FOR EACH ROW EXECUTE FUNCTION branch_from_warehouse();
CREATE INDEX idx_store_sale_returns_sale ON store_sale_returns (store_sale_id);
CREATE INDEX idx_store_sale_returns_created ON store_sale_returns (created_at);

CREATE TABLE store_sale_return_lines (
    id                   uuid          PRIMARY KEY,
    store_sale_return_id uuid          NOT NULL REFERENCES store_sale_returns (id) ON DELETE CASCADE,
    store_sale_line_id   uuid          NOT NULL REFERENCES store_sale_lines (id),
    line_number          smallint      NOT NULL,
    qty                  numeric(14,3) NOT NULL CHECK (qty > 0),
    restock              boolean       NOT NULL,
    line_amount          numeric(18,2) NOT NULL DEFAULT 0,
    cogs_amount          numeric(18,2) NOT NULL DEFAULT 0,
    CONSTRAINT uq_store_sale_return_lines UNIQUE (store_sale_return_id, line_number)
);
CREATE INDEX idx_store_sale_return_lines_line ON store_sale_return_lines (store_sale_line_id);

INSERT INTO document_number_configs (doc_type, prefix) VALUES ('STORE_SALE', 'SO'), ('STORE_SALE_RETURN', 'RSO');
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS store_sale_return_lines;
DROP TABLE IF EXISTS store_sale_returns;
DROP TABLE IF EXISTS store_sale_lines;
DROP TABLE IF EXISTS store_sales;
DELETE FROM document_sequences WHERE doc_type IN ('STORE_SALE', 'STORE_SALE_RETURN');
DELETE FROM document_number_configs WHERE doc_type IN ('STORE_SALE', 'STORE_SALE_RETURN');
`)
		},
	}
}
