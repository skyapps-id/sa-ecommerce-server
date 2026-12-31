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

	// Auth (RFC 0006)
	// AdminOrigins may send unsafe requests to /v1/admin (CSRF check).
	AdminOrigins []string
	// CookieSecure marks session cookies Secure; true outside local http.
	CookieSecure bool
	Session      struct {
		AdminTTL    time.Duration
		CustomerTTL time.Duration
	}

	// PublicURL is this API's own base URL, for links it hands out (the
	// sandbox simulators); FrontURL is the store's.
	PublicURL string
	FrontURL  string

	// SettingsSecret encrypts the provider keys saved from the dashboard
	// (RFC 0022 §5); keep it stable, or they must be filled in again.
	SettingsSecret string

	// Payment and shipping providers named here are used until the dashboard
	// saves its own; "sandbox" is built in for development and tests.
	Payment struct {
		Provider      string
		SandboxSecret string
		DOKU          struct {
			ClientID   string
			SecretKey  string
			Production bool
			// Methods the store offers itself; empty lets DOKU's page ask.
			Methods []string
		}
	}
	Shipping struct {
		Provider      string
		SandboxSecret string
		Biteship      struct {
			APIKey        string
			WebhookSecret string
			WebhookHeader string
			// Collection is "pickup" or "drop_off".
			Collection string
		}
		KiriminAja struct {
			APIKey     string
			Production bool
			// Payment is "credit" or "cash".
			Payment string
			PIN     string
		}
	}
	// Mail likewise: "sandbox" keeps the emails to read instead of sending them.
	Mail struct {
		Provider             string
		MailjetAPIKeyPublic  string
		MailjetAPIKeyPrivate string
		// SMTPDSN is smtp://user:password@host:port.
		SMTPDSN string
		// FromEmail must be a sender or domain validated at the provider.
		FromEmail string
	}
	// RoutingURL is an OSRM server that draws the drivers' way along the roads
	// (RFC 0023 §8); empty leaves the line out.
	RoutingURL string
	Order      struct {
		PaymentTTL time.Duration
		// TokenSecret derives guest order links; keep it stable, or old links stop working.
		TokenSecret string
	}

	// Uploads go to local disk until object storage is chosen (RFC 0004).
	Upload struct {
		Dir       string
		PublicURL string
	}

	// Backup holds the store's backups (RFC 0025).
	Backup struct {
		Dir string
		// KeepDaily is how many daily backups stay; 0 makes none by itself.
		KeepDaily int
		// Container has the PostgreSQL tools, when this machine does not.
		Container string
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
		CORSOrigins:   getEnvSlice("CORS_ALLOW_ORIGINS", []string{"http://localhost:5173", "http://localhost:5174", "http://localhost:5175"}),
		EnableSwagger: getEnv("ENABLE_SWAGGER", "false") == "true",
		AdminOrigins:  getEnvSlice("ADMIN_ORIGINS", []string{"http://localhost:5174", "http://localhost:5175"}),
		CookieSecure:  getEnv("COOKIE_SECURE", "false") == "true",
	}

	cfg.Session.AdminTTL = getEnvDuration("SESSION_ADMIN_TTL", 12*time.Hour)
	cfg.Session.CustomerTTL = getEnvDuration("SESSION_CUSTOMER_TTL", 30*24*time.Hour)

	cfg.PublicURL = getEnv("PUBLIC_API_URL", "http://localhost:8080")
	cfg.FrontURL = getEnv("FRONT_URL", "http://localhost:5173")
	cfg.SettingsSecret = getEnv("SETTINGS_SECRET", "")
	cfg.Payment.Provider = getEnv("PAYMENT_PROVIDER", "sandbox")
	cfg.Payment.SandboxSecret = getEnv("PAYMENT_SANDBOX_SECRET", "")
	cfg.Payment.DOKU.ClientID = getEnv("DOKU_CLIENT_ID", "")
	cfg.Payment.DOKU.SecretKey = getEnv("DOKU_SECRET_KEY", "")
	cfg.Payment.DOKU.Production = getEnv("DOKU_PRODUCTION", "false") == "true"
	cfg.Payment.DOKU.Methods = getEnvSlice("DOKU_METHODS", nil)
	cfg.Shipping.Provider = getEnv("SHIPPING_PROVIDER", "sandbox")
	cfg.Shipping.Biteship.APIKey = getEnv("BITESHIP_API_KEY", "")
	cfg.Shipping.Biteship.WebhookSecret = getEnv("BITESHIP_WEBHOOK_SECRET", "")
	cfg.Shipping.Biteship.WebhookHeader = getEnv("BITESHIP_WEBHOOK_HEADER", "")
	cfg.Shipping.Biteship.Collection = getEnv("BITESHIP_COLLECTION", "pickup")
	cfg.Shipping.KiriminAja.APIKey = getEnv("KIRIMINAJA_API_KEY", "")
	cfg.Shipping.KiriminAja.Production = getEnv("KIRIMINAJA_PRODUCTION", "false") == "true"
	cfg.Shipping.KiriminAja.Payment = getEnv("KIRIMINAJA_PAYMENT", "credit")
	cfg.Shipping.KiriminAja.PIN = getEnv("KIRIMINAJA_PIN", "")
	cfg.Shipping.SandboxSecret = getEnv("SHIPPING_SANDBOX_SECRET", "")
	cfg.Mail.Provider = getEnv("MAIL_PROVIDER", "sandbox")
	cfg.Mail.MailjetAPIKeyPublic = getEnv("MAILJET_API_KEY_PUBLIC", "")
	cfg.Mail.MailjetAPIKeyPrivate = getEnv("MAILJET_API_KEY_PRIVATE", "")
	cfg.Mail.SMTPDSN = getEnv("MAIL_DSN", "")
	cfg.Mail.FromEmail = getEnv("MAIL_FROM_EMAIL", "")
	cfg.RoutingURL = getEnv("ROUTING_URL", "")
	cfg.Order.PaymentTTL = getEnvDuration("ORDER_PAYMENT_TTL", 24*time.Hour)
	cfg.Order.TokenSecret = getEnv("ORDER_TOKEN_SECRET", "")

	cfg.Upload.Dir = getEnv("UPLOAD_DIR", "./uploads")
	cfg.Upload.PublicURL = getEnv("UPLOAD_PUBLIC_URL", "http://localhost:8080/uploads")

	cfg.Backup.Dir = getEnv("BACKUP_DIR", "./backups")
	cfg.Backup.KeepDaily = getEnvInt("BACKUP_KEEP_DAILY", 14)
	cfg.Backup.Container = getEnv("BACKUP_PG_CONTAINER", "")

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

// CORSCredentials reports whether browsers may send cookies cross-origin:
// never with a wildcard origin, which would let any site read admin data.
func (c *Config) CORSCredentials() bool {
	for _, o := range c.CORSOrigins {
		if o == "*" {
			return false
		}
	}
	return true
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
