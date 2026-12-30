package migration

import "database/sql"

// orderShippingProvidersMigration creates which carrier quoted an order's
// delivery (RFC 0022 §3): the one that collects it, whatever is chosen later.
func orderShippingProvidersMigration() Migration {
	return Migration{
		Version:     "2026123012",
		Description: "create order shipping providers",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
CREATE TABLE order_shipping_providers (
    order_id      uuid PRIMARY KEY REFERENCES orders (id) ON DELETE CASCADE,
    provider      text NOT NULL,
    -- instant, same_day, next_day, regular or cargo.
    service_group text NOT NULL DEFAULT ''
);`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `DROP TABLE IF EXISTS order_shipping_providers;`)
		},
	}
}
