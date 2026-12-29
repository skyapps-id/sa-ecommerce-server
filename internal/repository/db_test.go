package repository_test

import (
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/utils"
)

// testDB is a migrated, throwaway database: TEST_DATABASE_URL=postgres://...
func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	root, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "repo_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
	if _, err := root.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := driver.NewPostgresDB(u.String(), "silent")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() {
		_ = sqlDB.Close()
		if _, err := root.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Log(err)
		}
		_ = root.Close()
	})
	m := migration.NewMigrator(sqlDB)
	migration.RegisterAll(m)
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	return db
}
