package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

// Config holds all configuration for cloistr-me
type Config struct {
	Server        ServerConfig
	Database      DatabaseConfig
	Domain        string
	Relays        []string
	LND           LNDConfig
	BTCPay        BTCPayConfig
	InternalAPI   InternalAPIConfig
	EmailInternal EmailInternalConfig
	NWC           NWCConfig
	// NIP98Origins are the origins (scheme://host) a NIP-98 signed URL may
	// name. NIP98_ORIGINS, comma-separated; default DefaultNIP98Origins(Domain).
	NIP98Origins []string
	// DeniedAddrs are this deployment's own public addresses, never opened for
	// a user. SAFEFETCH_DENIED_ADDRS, comma-separated, or "none".
	DeniedAddrs []string
	// OwnRelays are hosts at those addresses that a wallet may still use as its
	// relay. SAFEFETCH_ALLOWED_HOSTS, comma-separated exact names. For wallet
	// connections only, never for payment providers.
	OwnRelays []string
}

// DefaultNIP98Origins are the hosts that route the API to this service:
// me.<domain> and the bare domain, over https.
func DefaultNIP98Origins(domain string) []string {
	return []string{"https://me." + domain, "https://" + domain}
}

// EmailInternalConfig points at cloistr-email's internal domain-admin API.
//
// This is cloistr-email's OWN inbound secret, not a reuse of our InternalAPI.Secret:
// each service has its own. Both values are required for the /admin/v1/domains
// proxy to register; with either missing the routes stay off.
type EmailInternalConfig struct {
	URL    string // e.g. http://cloistr-email.cloistr.svc.cluster.local:8080
	Secret string // Bearer token for cloistr-email's /internal/v1/domains/*
}

// NWCConfig holds Nostr Wallet Connect configuration
type NWCConfig struct {
	EncryptionKey string // 32-byte hex key for encrypting NWC secrets at rest
}

// InternalAPIConfig holds internal API configuration
type InternalAPIConfig struct {
	Secret string // Shared secret for internal service-to-service calls
}

// BTCPayConfig holds BTCPay Server configuration
type BTCPayConfig struct {
	URL           string
	APIKey        string
	StoreID       string
	WebhookSecret string // For verifying webhook signatures
}

// ServerConfig holds HTTP server configuration
type ServerConfig struct {
	Address string
}

// DatabaseConfig holds PostgreSQL connection configuration
type DatabaseConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	Database string
	SSLMode  string
}

// LNDConfig holds LND REST API configuration (for payment processing)
type LNDConfig struct {
	Host         string
	MacaroonPath string
	TLSCertPath  string
}

// Load loads configuration from environment variables
func Load() (*Config, error) {
	cfg := &Config{
		Server: ServerConfig{
			Address: getEnv("SERVER_ADDRESS", ":8080"),
		},
		Database: DatabaseConfig{
			Host:     getEnv("DB_HOST", "localhost"),
			Port:     getEnvInt("DB_PORT", 5432),
			User:     getEnv("DB_USER", "cloistr"),
			Password: getEnv("DB_PASSWORD", ""),
			Database: getEnv("DB_NAME", "cloistr"),
			SSLMode:  getEnv("DB_SSLMODE", "require"),
		},
		Domain: getEnv("DOMAIN", "cloistr.xyz"),
		Relays: getEnvSlice("DEFAULT_RELAYS", []string{"wss://relay.cloistr.xyz"}),
		LND: LNDConfig{
			Host:         getEnv("LND_REST_HOST", ""),
			MacaroonPath: getEnv("LND_MACAROON_PATH", ""),
			TLSCertPath:  getEnv("LND_TLS_CERT_PATH", ""),
		},
		BTCPay: BTCPayConfig{
			URL:           getEnv("BTCPAY_URL", ""),
			APIKey:        getEnv("BTCPAY_API_KEY", ""),
			StoreID:       getEnv("BTCPAY_STORE_ID", ""),
			WebhookSecret: getEnv("BTCPAY_WEBHOOK_SECRET", ""),
		},
		InternalAPI: InternalAPIConfig{
			Secret: getEnv("INTERNAL_API_SECRET", ""),
		},
		EmailInternal: EmailInternalConfig{
			URL:    strings.TrimSuffix(getEnv("EMAIL_INTERNAL_URL", ""), "/"),
			Secret: getEnv("EMAIL_INTERNAL_SECRET", ""),
		},
		NWC: NWCConfig{
			EncryptionKey: getEnv("NWC_ENCRYPTION_KEY", ""),
		},
	}

	cfg.NIP98Origins = getEnvSlice("NIP98_ORIGINS", DefaultNIP98Origins(cfg.Domain))

	if denied := strings.TrimSpace(os.Getenv("SAFEFETCH_DENIED_ADDRS")); denied == "" {
		slog.Warn("SAFEFETCH_DENIED_ADDRS is not set: this deployment's own public addresses are not refused for outgoing lookups")
	} else if denied != "none" {
		cfg.DeniedAddrs = strings.Split(denied, ",")
	}

	cfg.OwnRelays = getEnvSlice("SAFEFETCH_ALLOWED_HOSTS", nil)

	// Validate required fields
	if cfg.Database.Password == "" {
		return nil, fmt.Errorf("DB_PASSWORD is required")
	}

	return cfg, nil
}

// ConnectionString is the PostgreSQL connection string.
func (c *DatabaseConfig) ConnectionString() string {
	return c.ConnectionStringWithoutPassword() + " password=" + dsnValue(c.Password)
}

// ConnectionStringWithoutPassword is for psql, whose command line others on
// the machine can read.
func (c *DatabaseConfig) ConnectionStringWithoutPassword() string {
	return fmt.Sprintf("host=%s port=%d user=%s dbname=%s sslmode=%s",
		dsnValue(c.Host), c.Port, dsnValue(c.User), dsnValue(c.Database), dsnValue(c.SSLMode))
}

var dsnEscape = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

// dsnValue quotes v: unquoted, a space ends it and the rest is read as further
// settings, which the driver also quotes in its error. The same as
// cloistr-common's pgdsn.Value; take that once it is released.
func dsnValue(v string) string { return "'" + dsnEscape.Replace(v) + "'" }

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if i, err := strconv.Atoi(value); err == nil {
			return i
		}
	}
	return defaultValue
}

func getEnvSlice(key string, defaultValue []string) []string {
	if value := os.Getenv(key); value != "" {
		return strings.Split(value, ",")
	}
	return defaultValue
}
