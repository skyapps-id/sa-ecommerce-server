package migration

import "database/sql"

func itemNotesMigration() Migration {
	return Migration{
		Version:     "2026123005",
		Description: "create cart_item_notes and order_item_notes",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- What the shopper asks of one product, e.g. a colour or an engraving (RFC 0004
-- §3). Most items have none, so a row exists only for those that do.
CREATE TABLE cart_item_notes (
    cart_item_id uuid PRIMARY KEY REFERENCES cart_items (id) ON DELETE CASCADE,
    note         text NOT NULL CHECK (char_length(note) BETWEEN 1 AND 200)
);

-- Copied when the order is placed.
CREATE TABLE order_item_notes (
    order_item_id uuid PRIMARY KEY REFERENCES order_items (id) ON DELETE CASCADE,
    note          text NOT NULL CHECK (char_length(note) BETWEEN 1 AND 200)
);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS order_item_notes;
DROP TABLE IF EXISTS cart_item_notes;
`)
		},
	}
}
