// Package settings reads panel settings the way Pterodactyl's
// SettingsServiceProvider does: rows of the `settings` table named
// "settings::<key>" override values from the environment.
package settings

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
)

// Store caches the settings table.
type Store struct {
	db     *sqlx.DB
	ttl    time.Duration
	mu     sync.Mutex
	values map[string]string
	loaded time.Time
}

// New creates a Store.
func New(db *sqlx.DB) *Store { return &Store{db: db, ttl: 15 * time.Second} }

// envFallback maps setting keys to the environment variables Pterodactyl's
// config files read them from.
var envFallback = map[string]string{
	"app:name":                                            "APP_NAME",
	"app:locale":                                          "APP_LOCALE",
	"recaptcha:enabled":                                   "RECAPTCHA_ENABLED",
	"recaptcha:secret_key":                                "RECAPTCHA_SECRET_KEY",
	"recaptcha:website_key":                               "RECAPTCHA_WEBSITE_KEY",
	"pterodactyl:guzzle:timeout":                          "GUZZLE_TIMEOUT",
	"pterodactyl:guzzle:connect_timeout":                  "GUZZLE_CONNECT_TIMEOUT",
	"pterodactyl:auth:2fa_required":                       "APP_2FA_REQUIRED",
	"pterodactyl:client_features:allocations:enabled":     "PTERODACTYL_CLIENT_ALLOCATIONS_ENABLED",
	"pterodactyl:client_features:allocations:range_start": "PTERODACTYL_CLIENT_ALLOCATIONS_RANGE_START",
	"pterodactyl:client_features:allocations:range_end":   "PTERODACTYL_CLIENT_ALLOCATIONS_RANGE_END",
}

// Defaults from Pterodactyl's config files.
var defaults = map[string]string{
	"app:name":                                        "Pterodactyl",
	"app:locale":                                      "en",
	"recaptcha:enabled":                               "true",
	"recaptcha:secret_key":                            "6LcJcjwUAAAAALOcDJqAEYKTDhwELCkzUkNDQ0J5",
	"recaptcha:website_key":                           "6LcJcjwUAAAAAO_Xqjrtj9wWufUpYRnK6BW8lnfn",
	"pterodactyl:guzzle:timeout":                      "15",
	"pterodactyl:guzzle:connect_timeout":              "5",
	"pterodactyl:auth:2fa_required":                   "0",
	"pterodactyl:client_features:allocations:enabled": "false",
}

// Get returns a setting: the database value, else the environment, else
// Pterodactyl's default. "(true)", "(false)" and "(empty)" are normalised.
func (s *Store) Get(ctx context.Context, key string) string {
	v, ok := s.lookup(ctx, "settings::"+key)
	if !ok {
		if env, has := envFallback[key]; has {
			v, ok = os.LookupEnv(env)
		}
	}
	if !ok {
		v = defaults[key]
	}
	switch strings.ToLower(v) {
	case "true", "(true)":
		return "true"
	case "false", "(false)":
		return "false"
	case "empty", "(empty)":
		return ""
	case "null", "(null)":
		return ""
	}
	return v
}

// Bool returns a setting as a boolean.
func (s *Store) Bool(ctx context.Context, key string) bool {
	v := s.Get(ctx, key)
	return v == "true" || v == "1"
}

// Set writes a setting to the database.
func (s *Store) Set(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO settings (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)", "settings::"+key, value)
	s.mu.Lock()
	s.loaded = time.Time{}
	s.mu.Unlock()
	return err
}

func (s *Store) lookup(ctx context.Context, key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil && time.Since(s.loaded) > s.ttl {
		rows := []struct {
			Key   string `db:"key"`
			Value string `db:"value"`
		}{}
		if err := s.db.SelectContext(ctx, &rows, "SELECT `key`, `value` FROM settings"); err == nil {
			s.values = make(map[string]string, len(rows))
			for _, r := range rows {
				s.values[r.Key] = r.Value
			}
			s.loaded = time.Now()
		}
	}
	v, ok := s.values[key]
	return v, ok
}

// Raw returns a stored setting without defaults or normalisation; the key
// includes its "settings::" prefix.
func (s *Store) Raw(ctx context.Context, key string) (string, bool) { return s.lookup(ctx, key) }

// Invalidate drops the cache so the next read sees new values.
func (s *Store) Invalidate() {
	s.mu.Lock()
	s.loaded = time.Time{}
	s.mu.Unlock()
}

// DeletePrefix removes every stored setting whose key (without its
// "settings::" prefix) starts with prefix.
func (s *Store) DeletePrefix(ctx context.Context, prefix string) error {
	like := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace("settings::"+prefix) + "%"
	_, err := s.db.ExecContext(ctx, "DELETE FROM settings WHERE `key` LIKE ?", like)
	s.mu.Lock()
	s.loaded = time.Time{}
	s.mu.Unlock()
	return err
}
