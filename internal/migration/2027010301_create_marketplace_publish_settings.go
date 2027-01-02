package migration

import "database/sql"

// marketplacePublishMigration remembers how products of a category were put on
// a marketplace, for the next one (RFC 0031).
func marketplacePublishMigration() Migration {
	return Migration{
		Version:     "2027010301",
		Description: "create marketplace publish settings",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE marketplace_publish_settings (
    shop_id     uuid        NOT NULL REFERENCES marketplace_shops (id) ON DELETE CASCADE,
    -- A category of the store; the one at the marketplace is in settings.
    category_id uuid        NOT NULL REFERENCES categories (id) ON DELETE CASCADE,
    settings    jsonb       NOT NULL CHECK (jsonb_typeof(settings) = 'object'),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (shop_id, category_id)
);
CREATE INDEX idx_marketplace_publish_settings_category ON marketplace_publish_settings (category_id);
`)
		},
		Down: func(tx *sql.Tx) error { return exec(tx, `DROP TABLE IF EXISTS marketplace_publish_settings;`) },
	}
}
