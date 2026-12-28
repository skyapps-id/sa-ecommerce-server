package migration

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

// regionsData is built by cmd/regiondata (RFC 0007 W2).
//
//go:embed data/regions.tsv.gz
var regionsData []byte

func regionsMigration() Migration {
	return Migration{
		Version:     "2026122805",
		Description: "create regions (Kepmendagri) and add region and pin to addresses",
		Up: func(tx *sql.Tx) error {
			err := exec(tx, `
-- Administrative regions: province (level 1), regency/city (2), district (3),
-- village (4). The code carries the hierarchy: 11, 11.01, 11.01.01, 11.01.01.2001.
CREATE TABLE regions (
    code        varchar(13)  PRIMARY KEY,
    parent_code varchar(13),
    level       smallint     NOT NULL CHECK (level BETWEEN 1 AND 4),
    name        text         NOT NULL,
    postal_code char(5),
    latitude    numeric(9,6),
    longitude   numeric(9,6)
);
CREATE INDEX idx_regions_parent_name ON regions (parent_code, name);

-- region_code is the village; the names are a snapshot, so no FK: an address
-- stays readable when the region list is updated (RFC 0007 W4).
ALTER TABLE customer_addresses
    ADD COLUMN region_code varchar(13),
    ADD COLUMN village     text NOT NULL DEFAULT '',
    ADD COLUMN latitude    numeric(9,6),
    ADD COLUMN longitude   numeric(9,6),
    ADD CONSTRAINT ck_customer_addresses_pin CHECK ((latitude IS NULL) = (longitude IS NULL));
`)
			if err != nil {
				return err
			}
			return loadRegions(tx, regionsData)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
ALTER TABLE customer_addresses
    DROP CONSTRAINT IF EXISTS ck_customer_addresses_pin,
    DROP COLUMN IF EXISTS longitude,
    DROP COLUMN IF EXISTS latitude,
    DROP COLUMN IF EXISTS village,
    DROP COLUMN IF EXISTS region_code;
DROP TABLE IF EXISTS regions;
`)
		},
	}
}

type regionRow struct {
	code, parent, name string
	level              int
	postal, lat, lng   any
}

// parseRegions reads code, name, postal code, latitude, longitude per line.
func parseRegions(data []byte) ([]regionRow, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	var rows []regionRow
	sc := bufio.NewScanner(zr)
	for n := 1; sc.Scan(); n++ {
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 5 || f[0] == "" || f[1] == "" {
			return nil, fmt.Errorf("regions data line %d: malformed", n)
		}
		r := regionRow{code: f[0], name: f[1], level: strings.Count(f[0], ".") + 1,
			postal: nullable(f[2]), lat: nullable(f[3]), lng: nullable(f[4])}
		if i := strings.LastIndexByte(f[0], '.'); i > 0 {
			r.parent = f[0][:i]
		}
		rows = append(rows, r)
	}
	return rows, sc.Err()
}

func loadRegions(tx *sql.Tx, data []byte) error {
	rows, err := parseRegions(data)
	if err != nil {
		return err
	}
	const batch = 1000
	for start := 0; start < len(rows); start += batch {
		end := min(start+batch, len(rows))
		var q strings.Builder
		q.WriteString(`INSERT INTO regions (code, parent_code, level, name, postal_code, latitude, longitude) VALUES `)
		args := make([]any, 0, (end-start)*7)
		for i, r := range rows[start:end] {
			if i > 0 {
				q.WriteString(",")
			}
			p := len(args)
			fmt.Fprintf(&q, "($%d,$%d,$%d,$%d,$%d,$%d,$%d)", p+1, p+2, p+3, p+4, p+5, p+6, p+7)
			args = append(args, r.code, nullable(r.parent), r.level, r.name, r.postal, r.lat, r.lng)
		}
		if _, err := tx.Exec(q.String(), args...); err != nil {
			return fmt.Errorf("insert regions: %w", err)
		}
	}
	return nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
