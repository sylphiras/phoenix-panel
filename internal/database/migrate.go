package database

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"

	"github.com/jmoiron/sqlx"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// BaselineVersion is the migration that creates the Pterodactyl schema.
const BaselineVersion = "0001_pterodactyl_baseline"

// LatestPterodactylMigration is the newest upstream Laravel migration that
// the baseline schema matches. Databases older than this should be upgraded
// with Pterodactyl first (or by a later Phoenix release).
const LatestPterodactylMigration = "2024_07_13_091852_clear_unused_allocation_notes"

// Phoenix keeps its own migration history in a separate table so that the
// Laravel `migrations` table is never touched. This keeps a database usable
// by Pterodactyl and Phoenix at the same time, and makes switching back safe.
const historyTable = "phoenix_migrations"

// Migration is one SQL file in migrations/.
type Migration struct {
	Version string
	SQL     string
}

// MigrationStatus reports what the migrator found and did.
type MigrationStatus struct {
	// ExistingPterodactyl is true when the database already held a
	// Pterodactyl install, so the baseline was adopted rather than run.
	ExistingPterodactyl bool
	// PterodactylUpToDate is false when an existing install is missing the
	// latest upstream migration that Phoenix expects.
	PterodactylUpToDate bool
	Applied             []string
}

// Migrations returns all embedded migrations in order.
func Migrations() ([]Migration, error) {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		b, err := migrationFiles.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, Migration{Version: strings.TrimSuffix(e.Name(), ".sql"), SQL: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// Migrate brings the database up to date. db must be opened with
// multiStatements enabled (config.DBConfig.DSN(true)).
//
//   - Empty database: the Pterodactyl baseline schema is created, then any
//     Phoenix migrations run.
//   - Existing Pterodactyl database: the baseline is recorded as applied
//     without running it, so no existing table or row is changed.
func Migrate(ctx context.Context, db *sqlx.DB, log *slog.Logger) (*MigrationStatus, error) {
	status := &MigrationStatus{PterodactylUpToDate: true}

	if _, err := db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS `"+historyTable+"` ("+
		"`version` varchar(191) NOT NULL PRIMARY KEY, "+
		"`applied_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP"+
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci"); err != nil {
		return nil, fmt.Errorf("creating %s: %w", historyTable, err)
	}

	applied := map[string]bool{}
	var versions []string
	if err := db.SelectContext(ctx, &versions, "SELECT version FROM `"+historyTable+"`"); err != nil {
		return nil, err
	}
	for _, v := range versions {
		applied[v] = true
	}

	if !applied[BaselineVersion] {
		existing, upToDate, err := detectPterodactyl(ctx, db)
		if err != nil {
			return nil, err
		}
		if existing {
			status.ExistingPterodactyl = true
			status.PterodactylUpToDate = upToDate
			log.Info("existing Pterodactyl database found, adopting it without changes")
			if !upToDate {
				log.Warn("the Pterodactyl schema is older than Phoenix expects; update Pterodactyl before switching",
					"expected_migration", LatestPterodactylMigration)
			}
			if err := record(ctx, db, BaselineVersion); err != nil {
				return nil, err
			}
			applied[BaselineVersion] = true
		}
	}

	migrations, err := Migrations()
	if err != nil {
		return nil, err
	}
	for _, m := range migrations {
		if applied[m.Version] {
			continue
		}
		log.Info("applying migration", "version", m.Version)
		// MySQL commits DDL implicitly, so a transaction would not help here.
		if _, err := db.ExecContext(ctx, m.SQL); err != nil {
			return nil, fmt.Errorf("migration %s: %w", m.Version, err)
		}
		if err := record(ctx, db, m.Version); err != nil {
			return nil, err
		}
		status.Applied = append(status.Applied, m.Version)
	}
	return status, nil
}

func record(ctx context.Context, db *sqlx.DB, version string) error {
	_, err := db.ExecContext(ctx, "INSERT INTO `"+historyTable+"` (version) VALUES (?)", version)
	return err
}

// detectPterodactyl reports whether the Laravel migrations table exists with
// Pterodactyl rows in it, and whether the newest expected one is present.
func detectPterodactyl(ctx context.Context, db *sqlx.DB) (existing, upToDate bool, err error) {
	var n int
	err = db.GetContext(ctx, &n, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name IN ('migrations', 'users', 'servers', 'nodes')")
	if err != nil {
		return false, false, err
	}
	if n == 0 {
		return false, true, nil
	}
	if n < 4 {
		return false, false, errors.New("database is not empty but does not look like a Pterodactyl database; refusing to migrate it")
	}
	var found string
	err = db.GetContext(ctx, &found, "SELECT migration FROM migrations WHERE migration = ?", LatestPterodactylMigration)
	if errors.Is(err, sql.ErrNoRows) {
		return true, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return true, true, nil
}
