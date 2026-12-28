package config

import (
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	AppName       string
	ServerPort    string
	LogLevel      string
	EnableCORS    bool
	CORSOrigins   []string
	EnableSwagger bool

	// Uploads go to local disk until object storage is chosen (RFC 0004).
	Upload struct {
		Dir       string
		PublicURL string
	}

	DB struct {
		Host     string
		Port     string
		User     string
		Password string
		Name     string
		SSLMode  string
		LogLevel string
	}
}

// Load reads the environment; a .env file in the working directory is used
// for development and never overrides variables that are already set.
func Load() *Config {
	_ = godotenv.Load()

	cfg := &Config{
		AppName:       getEnv("APP_NAME", "sa-ecommerce"),
		ServerPort:    getEnv("SERVER_PORT", "8080"),
		LogLevel:      getEnv("LOG_LEVEL", "info"),
		EnableCORS:    getEnv("ENABLE_CORS", "true") == "true",
		CORSOrigins:   getEnvSlice("CORS_ALLOW_ORIGINS", []string{"*"}),
		EnableSwagger: getEnv("ENABLE_SWAGGER", "false") == "true",
	}

	cfg.Upload.Dir = getEnv("UPLOAD_DIR", "./uploads")
	cfg.Upload.PublicURL = getEnv("UPLOAD_PUBLIC_URL", "http://localhost:8080/uploads")

	cfg.DB.Host = getEnv("DB_HOST", "localhost")
	cfg.DB.Port = getEnv("DB_PORT", "5432")
	cfg.DB.User = getEnv("DB_USER", "postgres")
	cfg.DB.Password = getEnv("DB_PASSWORD", "postgres")
	cfg.DB.Name = getEnv("DB_NAME", "sa_ecommerce")
	cfg.DB.SSLMode = getEnv("DB_SSLMODE", "disable")
	cfg.DB.LogLevel = getEnv("DB_LOG_LEVEL", "warn")

	return cfg
}

// DatabaseURL builds the postgres URL; the password is escaped, so it may
// contain any character.
func (c *Config) DatabaseURL() string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(c.DB.User, c.DB.Password),
		Host:     net.JoinHostPort(c.DB.Host, c.DB.Port),
		Path:     c.DB.Name,
		RawQuery: url.Values{"sslmode": {c.DB.SSLMode}, "TimeZone": {"UTC"}}.Encode(),
	}
	return u.String()
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		if n, err := strconv.Atoi(v); err == nil {
			return time.Duration(n) * time.Second
		}
	}
	return fallback
}

func getEnvSlice(key string, fallback []string) []string {
	if v := os.Getenv(key); v != "" {
		parts := strings.Split(v, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				out = append(out, t)
			}
		}
		return out
	}
	return fallback
}
