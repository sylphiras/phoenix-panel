// Package testdb gives tests a migrated, empty MySQL/MariaDB database.
// Tests are skipped unless PHOENIX_TEST_DSN is set. Each caller gets its
// own database (the DSN's database name plus a suffix), so packages that
// run in parallel do not share tables.
package testdb

import (
	"context"
	"io"
	"log/slog"
	"os"
	"regexp"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/database"
)

var safe = regexp.MustCompile(`[^a-z0-9_]`)

// Open creates (or empties) the database "<name>_<suffix>", runs the
// migrations and returns it.
func Open(t *testing.T, suffix string) *sqlx.DB {
	t.Helper()
	dsn := os.Getenv("PHOENIX_TEST_DSN")
	if dsn == "" {
		t.Skip("PHOENIX_TEST_DSN not set")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := cfg.DBName + "_" + safe.ReplaceAllString(suffix, "_")
	cfg.DBName = ""
	cfg.MultiStatements = true
	cfg.ParseTime = true
	root, err := sqlx.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	root.MustExec("DROP DATABASE IF EXISTS `" + name + "`")
	root.MustExec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	root.Close()
	cfg.DBName = name
	db, err := sqlx.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := database.Migrate(context.Background(), db, Log()); err != nil {
		t.Fatal(err)
	}
	return db
}

// Log discards output.
func Log() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
