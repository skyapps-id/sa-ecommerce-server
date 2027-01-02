// Command admin adds an Owner of the dashboard (RFC 0006 S9, 0021 P6); they add
// the other users there.
//
//	go run ./cmd/admin create --email owner@toko.id --name "Owner"
//
// With --demo it adds an account for strangers instead: it sees everything, but
// cannot change passwords, users, settings or the catalog, nor delete anything.
//
// The password comes from ADMIN_PASSWORD, or is read from stdin.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "create" {
		fmt.Fprintln(os.Stderr, "usage: admin create --email EMAIL --name NAME [--demo]")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("create", flag.ExitOnError)
	email := fs.String("email", "", "admin email")
	name := fs.String("name", "", "admin name")
	demo := fs.Bool("demo", false, "an account for strangers to look around with")
	_ = fs.Parse(os.Args[2:])
	if *email == "" || *name == "" {
		fs.Usage()
		os.Exit(2)
	}

	pw, err := readPassword()
	if err != nil {
		fail(err)
	}

	cfg := config.Load()
	logger.Init(os.Stderr, cfg.LogLevel)
	db, err := driver.NewPostgresDB(cfg.DatabaseURL(), cfg.DB.LogLevel)
	if err != nil {
		fail(fmt.Errorf("connect database: %w", err))
	}
	ctn, err := container.New(cfg, db)
	if err != nil {
		fail(err)
	}

	create := ctn.AuthUsecase.CreateAdmin
	if *demo {
		create = ctn.AuthUsecase.CreateDemo
	}
	a, err := create(context.Background(), *email, *name, pw)
	if err != nil {
		fail(err)
	}
	ctn.AuditUsecase.Record(context.Background(), entity.AuditLog{Actor: "cmd/admin", Action: "user.create", Entity: "user", EntityID: a.ID, Label: a.Email})
	fmt.Printf("admin created: %s <%s>\n", a.Name, a.Email)
}

func readPassword() (string, error) {
	if pw := os.Getenv("ADMIN_PASSWORD"); pw != "" {
		return pw, nil
	}
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "Password: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("read password: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func fail(err error) {
	if appErr, ok := err.(*apperror.AppError); ok {
		fmt.Fprintf(os.Stderr, "error: %s %v\n", appErr.Message, appErr.Details)
	} else {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
	}
	os.Exit(1)
}
