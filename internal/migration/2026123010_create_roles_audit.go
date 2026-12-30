package migration

import "database/sql"

// rolesAuditMigration creates roles, who has them, and the audit log (RFC 0021).
func rolesAuditMigration() Migration {
	return Migration{
		Version:     "2026123010",
		Description: "create roles, admin roles and audit logs",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- code is set for the built-in roles only; the UI translates their names. The
-- permissions of 'owner' are not read: it always has them all.
CREATE TABLE roles (
    id          uuid        PRIMARY KEY,
    code        text        CHECK (code <> ''),
    name        text        NOT NULL CHECK (name <> ''),
    permissions jsonb       NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(permissions) = 'array'),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_roles_code ON roles (code);
CREATE UNIQUE INDEX uq_roles_name ON roles (lower(name));

INSERT INTO roles (id, code, name, permissions) VALUES
    (gen_random_uuid(), 'owner', 'Owner', '[]'),
    (gen_random_uuid(), 'manager', 'Manajer', '["order.view","order.process","order.cancel","order.refund","customer.view",
        "banner.manage","promotion.view","promotion.manage","review.manage","product.view","product.manage",
        "warehouse.manage","supplier.manage","stock.view","stock.adjust","stock.opname","stock.transfer",
        "purchase.view","purchase.manage","purchase.pay","purchase.void","cash.view","cash.manage","cash.void",
        "cash.account","ledger.view","report.sales","report.finance","report.stock","report.purchase",
        "settings.manage","audit.view"]'),
    (gen_random_uuid(), 'orders', 'Staf Pesanan', '["order.view","order.process","order.cancel","customer.view",
        "review.manage","product.view","stock.view"]'),
    (gen_random_uuid(), 'warehouse', 'Staf Gudang', '["order.view","order.process","product.view","stock.view",
        "stock.adjust","stock.opname","stock.transfer","purchase.view","report.stock"]'),
    (gen_random_uuid(), 'finance', 'Staf Keuangan', '["order.view","order.refund","supplier.manage","purchase.view",
        "purchase.pay","purchase.void","cash.view","cash.manage","cash.void","cash.account","ledger.view",
        "ledger.manage","ledger.close","report.sales","report.finance","report.stock","report.purchase"]'),
    (gen_random_uuid(), 'marketing', 'Staf Marketing', '["customer.view","banner.manage","promotion.view",
        "promotion.manage","review.manage","product.view","report.sales"]');

-- An admin without a row may do nothing.
CREATE TABLE admin_roles (
    admin_id uuid PRIMARY KEY REFERENCES admins (id) ON DELETE CASCADE,
    role_id  uuid NOT NULL REFERENCES roles (id)
);
CREATE INDEX idx_admin_roles_role ON admin_roles (role_id);
-- Until now every admin could do everything.
INSERT INTO admin_roles (admin_id, role_id) SELECT a.id, r.id FROM admins a CROSS JOIN roles r WHERE r.code = 'owner';

-- Ids are UUIDv7, so their order is the order in time.
CREATE TABLE audit_logs (
    id          uuid        PRIMARY KEY,
    occurred_at timestamptz NOT NULL,
    admin_id    uuid        REFERENCES admins (id),
    actor       text        NOT NULL DEFAULT '',
    action      text        NOT NULL CHECK (action <> ''),
    entity      text        NOT NULL CHECK (entity <> ''),
    entity_id   text        NOT NULL DEFAULT '',
    label       text        NOT NULL DEFAULT '',
    changes     jsonb       NOT NULL DEFAULT '[]',
    ip          text        NOT NULL DEFAULT '',
    user_agent  text        NOT NULL DEFAULT ''
);
CREATE INDEX idx_audit_logs_admin ON audit_logs (admin_id, id DESC);
CREATE INDEX idx_audit_logs_entity ON audit_logs (entity, id DESC);
CREATE INDEX idx_audit_logs_occurred ON audit_logs (occurred_at);
-- The log is searched by the start of a label.
CREATE INDEX idx_audit_logs_label ON audit_logs (lower(label) text_pattern_ops);

-- A log that can be changed proves nothing.
CREATE FUNCTION audit_logs_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_logs only takes new rows';
END $$;
CREATE TRIGGER trg_audit_logs_append_only BEFORE UPDATE OR DELETE OR TRUNCATE ON audit_logs
    FOR EACH STATEMENT EXECUTE FUNCTION audit_logs_append_only();
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS audit_logs;
DROP FUNCTION IF EXISTS audit_logs_append_only();
DROP TABLE IF EXISTS admin_roles;
DROP TABLE IF EXISTS roles;
`)
		},
	}
}
