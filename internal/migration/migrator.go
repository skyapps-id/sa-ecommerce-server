// Package migration holds the versioned schema migrations as Go code.
//
// Migrations run only through cmd/migrate; the API server never changes the
// schema. Down is a development tool.
package migration

import (
	"database/sql"
	"fmt"
	"time"
)

type Migration struct {
	Version     string
	Description string
	// Up and Down run in the same transaction as the migrations row, so a
	// failed migration never leaves half a schema behind.
	Up   func(tx *sql.Tx) error
	Down func(tx *sql.Tx) error
}

type Migrator struct {
	db         *sql.DB
	migrations []Migration
}

// Newest is the version of the last migration registered.
func (m *Migrator) Newest() string {
	if len(m.migrations) == 0 {
		return ""
	}
	return m.migrations[len(m.migrations)-1].Version
}

// Status of one registered migration; AppliedAt nil means pending.
type Status struct {
	Version     string
	Description string
	AppliedAt   *time.Time
}

func NewMigrator(db *sql.DB) *Migrator {
	return &Migrator{db: db}
}

func (m *Migrator) Register(migration Migration) {
	m.migrations = append(m.migrations, migration)
}

const createMigrationsTable = `
	CREATE TABLE IF NOT EXISTS migrations (
		version VARCHAR(255) PRIMARY KEY,
		description TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);`

func (m *Migrator) ensureTable() error {
	_, err := m.db.Exec(createMigrationsTable)
	return err
}

func (m *Migrator) applied() (map[string]time.Time, error) {
	rows := make(map[string]time.Time)
	r, err := m.db.Query(`SELECT version, applied_at FROM migrations;`)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	for r.Next() {
		var version string
		var at time.Time
		if err := r.Scan(&version, &at); err != nil {
			return nil, err
		}
		rows[version] = at
	}
	return rows, r.Err()
}

func (m *Migrator) Status() ([]Status, error) {
	if err := m.ensureTable(); err != nil {
		return nil, fmt.Errorf("failed to ensure migrations table: %w", err)
	}
	applied, err := m.applied()
	if err != nil {
		return nil, fmt.Errorf("failed to list applied migrations: %w", err)
	}

	out := make([]Status, 0, len(m.migrations))
	for _, mig := range m.migrations {
		s := Status{Version: mig.Version, Description: mig.Description}
		if at, ok := applied[mig.Version]; ok {
			s.AppliedAt = &at
		}
		out = append(out, s)
	}
	return out, nil
}

func (m *Migrator) Up() error {
	if err := m.ensureTable(); err != nil {
		return fmt.Errorf("failed to ensure migrations table: %w", err)
	}

	applied, err := m.applied()
	if err != nil {
		return fmt.Errorf("failed to list applied migrations: %w", err)
	}

	for _, mig := range m.migrations {
		if _, ok := applied[mig.Version]; ok {
			continue
		}
		err := m.inTx(func(tx *sql.Tx) error {
			if err := mig.Up(tx); err != nil {
				return err
			}
			_, err := tx.Exec(`INSERT INTO migrations (version, description) VALUES ($1, $2);`, mig.Version, mig.Description)
			return err
		})
		if err != nil {
			return fmt.Errorf("migration %s (%s) failed: %w", mig.Version, mig.Description, err)
		}
		fmt.Printf("applied %s (%s)\n", mig.Version, mig.Description)
	}
	return nil
}

// Down rolls back the latest applied migration only.
func (m *Migrator) Down() error {
	if err := m.ensureTable(); err != nil {
		return fmt.Errorf("failed to ensure migrations table: %w", err)
	}

	applied, err := m.applied()
	if err != nil {
		return fmt.Errorf("failed to list applied migrations: %w", err)
	}

	for i := len(m.migrations) - 1; i >= 0; i-- {
		mig := m.migrations[i]
		if _, ok := applied[mig.Version]; !ok {
			continue
		}
		err := m.inTx(func(tx *sql.Tx) error {
			if err := mig.Down(tx); err != nil {
				return err
			}
			_, err := tx.Exec(`DELETE FROM migrations WHERE version = $1;`, mig.Version)
			return err
		})
		if err != nil {
			return fmt.Errorf("rollback migration %s (%s) failed: %w", mig.Version, mig.Description, err)
		}
		fmt.Printf("rolled back %s (%s)\n", mig.Version, mig.Description)
		return nil
	}
	return nil
}

func (m *Migrator) inTx(fn func(tx *sql.Tx) error) error {
	tx, err := m.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
