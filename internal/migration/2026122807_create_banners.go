package migration

import "database/sql"

func bannersMigration() Migration {
	return Migration{
		Version:     "2026122807",
		Description: "create banners",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Home page banners (RFC 0008). A banner is live when it is active and now is
-- inside [starts_at, ends_at); a NULL bound is open.
CREATE TABLE banners (
    id               uuid        PRIMARY KEY,
    title            text        NOT NULL,
    image_url        text        NOT NULL,
    mobile_image_url text,
    link_url         text,
    is_active        boolean     NOT NULL DEFAULT true,
    sort_order       int         NOT NULL DEFAULT 0,
    starts_at        timestamptz,
    ends_at          timestamptz,
    translations     jsonb       NOT NULL DEFAULT '{}',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_banners_window CHECK (starts_at IS NULL OR ends_at IS NULL OR starts_at < ends_at)
);
CREATE INDEX idx_banners_sort ON banners (sort_order, created_at);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `DROP TABLE IF EXISTS banners;`)
		},
	}
}
