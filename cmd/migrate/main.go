package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/migration"
)

func main() {
	cfg := config.Load()

	db, err := sql.Open("pgx", cfg.DatabaseURL())
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}

	m := migration.NewMigrator(db)
	migration.RegisterAll(m)

	command := "up"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	switch command {
	case "up":
		if err := m.Up(); err != nil {
			log.Fatalf("migration up failed: %v", err)
		}
		log.Println("all migrations applied")
	case "down":
		if err := m.Down(); err != nil {
			log.Fatalf("migration down failed: %v", err)
		}
		log.Println("last migration rolled back")
	case "status":
		list, err := m.Status()
		if err != nil {
			log.Fatalf("migration status failed: %v", err)
		}
		for _, s := range list {
			state := "pending"
			if s.AppliedAt != nil {
				state = "applied " + s.AppliedAt.Format("2006-01-02 15:04:05")
			}
			fmt.Printf("%s  %-40s  %s\n", s.Version, s.Description, state)
		}
	default:
		log.Fatalf("unknown command %q, expected \"up\", \"down\" or \"status\"", command)
	}
}
