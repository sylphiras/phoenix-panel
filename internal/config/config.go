// Package config loads Phoenix settings.
//
// Phoenix reads the same .env keys as the Pterodactyl Panel (APP_KEY, APP_URL,
// DB_HOST, DB_PORT, DB_DATABASE, DB_USERNAME, DB_PASSWORD, ...). That lets an
// existing Pterodactyl install be pointed at Phoenix without converting any
// configuration. Phoenix-specific settings use the PHOENIX_ prefix.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/joho/godotenv"
)

// Config is the runtime configuration of the panel.
type Config struct {
	// AppKey is Laravel's APP_KEY, used to decrypt values Pterodactyl stored
	// encrypted (node daemon tokens, database host passwords, TOTP secrets).
	AppKey   string
	AppURL   string
	AppName  string
	Timezone string
	Locale   string

	DB DBConfig

	// Listen is the address the HTTP server binds to.
	Listen string
}

// DBConfig holds MySQL/MariaDB connection settings.
type DBConfig struct {
	Host     string
	Port     int
	Database string
	Username string
	Password string
	Socket   string
}

// Load reads configuration from the given .env file (if it exists) and the
// process environment. Real environment variables win over the file.
func Load(envFile string) (*Config, error) {
	if envFile != "" {
		if err := godotenv.Load(envFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("reading %s: %w", envFile, err)
		}
	}

	port, err := strconv.Atoi(get("DB_PORT", "3306"))
	if err != nil {
		return nil, fmt.Errorf("DB_PORT must be a number: %w", err)
	}

	cfg := &Config{
		AppKey:   os.Getenv("APP_KEY"),
		AppURL:   strings.TrimRight(get("APP_URL", "http://localhost"), "/"),
		AppName:  get("APP_NAME", "Phoenix"),
		Timezone: get("APP_TIMEZONE", "UTC"),
		Locale:   get("APP_LOCALE", "en"),
		DB: DBConfig{
			Host:     get("DB_HOST", "127.0.0.1"),
			Port:     port,
			Database: get("DB_DATABASE", "panel"),
			Username: get("DB_USERNAME", "pterodactyl"),
			Password: os.Getenv("DB_PASSWORD"),
			Socket:   os.Getenv("DB_SOCKET"),
		},
		Listen: get("PHOENIX_LISTEN", ":8080"),
	}

	if _, err := url.Parse(cfg.AppURL); err != nil {
		return nil, fmt.Errorf("APP_URL is not a valid URL: %w", err)
	}
	return cfg, nil
}

// DSN builds a go-sql-driver/mysql connection string. multiStatements is only
// enabled for the migrator, which needs to run whole SQL files.
func (d DBConfig) DSN(multiStatements bool) string {
	c := mysql.NewConfig()
	c.User = d.Username
	c.Passwd = d.Password
	c.DBName = d.Database
	if d.Socket != "" {
		c.Net = "unix"
		c.Addr = d.Socket
	} else {
		c.Net = "tcp"
		c.Addr = fmt.Sprintf("%s:%d", d.Host, d.Port)
	}
	// Pterodactyl stores timestamps in UTC.
	c.ParseTime = true
	c.Loc = time.UTC
	c.Collation = "utf8mb4_unicode_ci"
	c.MultiStatements = multiStatements
	return c.FormatDSN()
}

func get(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
