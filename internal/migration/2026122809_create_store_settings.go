package migration

import "database/sql"

func storeSettingsMigration() Migration {
	return Migration{
		Version:     "2026122809",
		Description: "create store_settings",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Store-wide settings edited in the admin, one JSON document per key
-- ('shipping': origin, couriers offered, the store's own courier, pick-up).
CREATE TABLE store_settings (
    key        text        PRIMARY KEY,
    value      jsonb       NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `DROP TABLE IF EXISTS store_settings;`)
		},
	}
}
