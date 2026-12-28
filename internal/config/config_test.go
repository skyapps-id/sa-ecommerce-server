package config

import (
	"net/url"
	"testing"
)

func TestDatabaseURLEscapesPassword(t *testing.T) {
	cfg := &Config{}
	cfg.DB.Host, cfg.DB.Port, cfg.DB.User = "db", "5432", "app"
	cfg.DB.Password, cfg.DB.Name, cfg.DB.SSLMode = "p@ss:w/rd?", "shop", "disable"

	u, err := url.Parse(cfg.DatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	if pw, _ := u.User.Password(); pw != cfg.DB.Password {
		t.Fatalf("password = %q, want %q", pw, cfg.DB.Password)
	}
	if u.Host != "db:5432" || u.Path != "/shop" || u.Query().Get("sslmode") != "disable" {
		t.Fatalf("unexpected url %s", u)
	}
}

func TestCORSCredentialsNeverWithWildcard(t *testing.T) {
	cfg := &Config{CORSOrigins: []string{"http://localhost:5174"}}
	if !cfg.CORSCredentials() {
		t.Fatal("explicit origins should allow credentials")
	}
	cfg.CORSOrigins = append(cfg.CORSOrigins, "*")
	if cfg.CORSCredentials() {
		t.Fatal("wildcard origin must not allow credentials")
	}
}
