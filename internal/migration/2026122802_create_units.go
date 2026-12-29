package migration

import "database/sql"

func unitsMigration() Migration {
	return Migration{
		Version:     "2026122802",
		Description: "create units of measure",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- Units (RFC 0010 §1). Stock is always in the variant's base unit; other
-- units carry a factor to it and are used by stock documents and purchases.
CREATE TABLE units_of_measure (
    id            uuid        PRIMARY KEY,
    code          text        NOT NULL,
    name          text        NOT NULL,
    allow_decimal boolean     NOT NULL DEFAULT false,
    is_active     boolean     NOT NULL DEFAULT true,
    is_system     boolean     NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_units_of_measure_code ON units_of_measure (upper(code));

INSERT INTO units_of_measure (id, code, name, allow_decimal, is_system) VALUES
    (gen_random_uuid(), 'PCS', 'Pieces', false, true),
    (gen_random_uuid(), 'PAK', 'Pak', false, true),
    (gen_random_uuid(), 'DUS', 'Dus', false, true),
    (gen_random_uuid(), 'LUSIN', 'Lusin', false, true),
    (gen_random_uuid(), 'BTL', 'Botol', false, true),
    (gen_random_uuid(), 'SACHET', 'Sachet', false, true),
    (gen_random_uuid(), 'BOX', 'Box', false, true),
    (gen_random_uuid(), 'KG', 'Kilogram', true, true),
    (gen_random_uuid(), 'G', 'Gram', true, true),
    (gen_random_uuid(), 'L', 'Liter', true, true),
    (gen_random_uuid(), 'ML', 'Mililiter', true, true),
    (gen_random_uuid(), 'M', 'Meter', true, true);
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS units_of_measure;
`)
		},
	}
}
