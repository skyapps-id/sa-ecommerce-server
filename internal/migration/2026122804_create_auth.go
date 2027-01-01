package migration

import "database/sql"

func authMigration() Migration {
	return Migration{
		Version:     "2026122804",
		Description: "create admins, customers, addresses and sessions",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Back-office users (RFC 0006). Created with cmd/admin; email is stored lowercase.
CREATE TABLE admins (
    id            uuid        PRIMARY KEY,
    email         text        NOT NULL,
    name          text        NOT NULL,
    password_hash text        NOT NULL,
    is_active     boolean     NOT NULL DEFAULT true,
    last_login_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_admins_email ON admins (email);

-- Everyone who buys, online and in the stores (RFC 0015). password_hash is NULL
-- for accounts that only sign in with a provider such as Google
-- (customer_identities), and for those a store added who have no account yet.
CREATE TABLE customers (
    id                uuid          PRIMARY KEY,
    -- NULL for some of those a store added.
    email             text,
    name              text          NOT NULL,
    phone             text,
    password_hash     text,
    email_verified_at timestamptz,
    avatar_url        text,
    last_login_at     timestamptz,
    address           text          NOT NULL DEFAULT '',
    notes             text          NOT NULL DEFAULT '',
    -- The most they may owe the stores at once; NULL is no limit.
    credit_limit      numeric(18,2) CHECK (credit_limit >= 0),
    credit_allowed    boolean       NOT NULL DEFAULT true,
    created_at        timestamptz   NOT NULL DEFAULT now(),
    updated_at        timestamptz   NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_customers_email ON customers (email);
-- The same phone, however it is written: 0812…, 62812… and +62 812… are one.
CREATE INDEX idx_customers_phone ON customers (regexp_replace(regexp_replace(phone, '[^0-9]', '', 'g'), '^(62|0)', ''));
CREATE UNIQUE INDEX uq_customers_store_phone ON customers (regexp_replace(regexp_replace(phone, '[^0-9]', '', 'g'), '^(62|0)', ''))
    WHERE email IS NULL;

-- Third-party sign-in (Google), keyed by the provider's stable subject id.
CREATE TABLE customer_identities (
    id          uuid        PRIMARY KEY,
    customer_id uuid        NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    provider    text        NOT NULL,
    subject     text        NOT NULL,
    email       text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_customer_identities_provider_subject ON customer_identities (provider, subject);
CREATE INDEX idx_customer_identities_customer_id ON customer_identities (customer_id);

-- Saved shipping addresses; at most one default per customer.
CREATE TABLE customer_addresses (
    id             uuid         PRIMARY KEY,
    customer_id    uuid         NOT NULL REFERENCES customers (id) ON DELETE CASCADE,
    label          text         NOT NULL,
    recipient_name text         NOT NULL,
    phone          text         NOT NULL,
    address_line   text         NOT NULL,
    district       text         NOT NULL,
    city           text         NOT NULL,
    province       text         NOT NULL,
    postal_code    text         NOT NULL,
    -- region_code is the village; the names are a snapshot, so no FK: an address
    -- stays readable when the region list is updated (RFC 0007 W4).
    region_code    varchar(13),
    village        text         NOT NULL DEFAULT '',
    latitude       numeric(9,6),
    longitude      numeric(9,6),
    area_id        text,
    note           text         NOT NULL DEFAULT '',
    is_default     boolean      NOT NULL DEFAULT false,
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT ck_customer_addresses_pin CHECK ((latitude IS NULL) = (longitude IS NULL))
);
CREATE INDEX idx_customer_addresses_customer_id ON customer_addresses (customer_id);
CREATE UNIQUE INDEX uq_customer_addresses_default ON customer_addresses (customer_id) WHERE is_default;

-- Opaque sessions for admins and customers; only sha256(token) is stored.
CREATE TABLE sessions (
    id           uuid        PRIMARY KEY,
    token_hash   text        NOT NULL,
    subject_type text        NOT NULL CHECK (subject_type IN ('admin', 'customer')),
    subject_id   uuid        NOT NULL,
    user_agent   text        NOT NULL DEFAULT '',
    ip           text        NOT NULL DEFAULT '',
    expires_at   timestamptz NOT NULL,
    last_used_at timestamptz NOT NULL DEFAULT now(),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_sessions_token_hash ON sessions (token_hash);
CREATE INDEX idx_sessions_subject ON sessions (subject_type, subject_id);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS customer_addresses;
DROP TABLE IF EXISTS customer_identities;
DROP TABLE IF EXISTS customers;
DROP TABLE IF EXISTS admins;
`)
		},
	}
}
