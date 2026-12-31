// Command backup makes and restores backups (RFC 0025).
//
//	go run ./cmd/backup create
//	go run ./cmd/backup list
//	go run ./cmd/backup restore FILE
//
// Stop the server before a restore. FILE is a path, or a name in BACKUP_DIR.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/backup/pgdump"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/pkg/clock"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	cfg := config.Load()
	store, err := pgdump.New(pgdump.Config{DatabaseURL: cfg.DatabaseURL(), Dir: cfg.Backup.Dir, UploadDir: cfg.Upload.Dir,
		KeepDaily: cfg.Backup.KeepDaily, Container: cfg.Backup.Container})
	if err != nil {
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "create":
		b, err := store.Create(ctx, entity.BackupManual, cfg.AppName)
		if err != nil {
			return err
		}
		show(*b)
		return nil
	case len(args) == 1 && args[0] == "list":
		list, err := store.List()
		for _, b := range list {
			show(b)
		}
		return err
	case len(args) == 2 && args[0] == "restore":
		return restore(ctx, cfg, store, args[1])
	}
	return fmt.Errorf("usage: backup create | list | restore FILE")
}

func show(b entity.Backup) {
	fmt.Printf("%s  %-11s %8.1f MB  %s\n", b.CreatedAt.In(clock.Jakarta).Format("2006-01-02 15:04"), b.Kind, float64(b.Bytes)/1e6, b.Name)
}

func restore(ctx context.Context, cfg *config.Config, store *pgdump.Store, file string) error {
	if filepath.Base(file) == file {
		if _, err := os.Stat(file); err != nil {
			file = filepath.Join(cfg.Backup.Dir, file)
		}
	}
	fmt.Printf("This replaces everything in database %q with %s.\nType the database's name to go on: ", cfg.DB.Name, filepath.Base(file))
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if strings.TrimSpace(line) != cfg.DB.Name {
		return fmt.Errorf("cancelled, nothing changed")
	}

	db, err := sql.Open("pgx", cfg.DatabaseURL())
	if err != nil {
		return err
	}
	defer db.Close()
	m := migration.NewMigrator(db)
	migration.RegisterAll(m)
	b, before, err := store.Restore(ctx, file, m.Newest())
	if before != nil {
		fmt.Printf("the data from before is kept in %s\n", before.Name)
	}
	if err != nil {
		return err
	}
	// An older backup gets the tables added since.
	if err := m.Up(); err != nil {
		return err
	}
	fmt.Printf("restored: %s, made %s\n", b.Store, b.CreatedAt.In(clock.Jakarta).Format("2006-01-02 15:04"))
	return nil
}
