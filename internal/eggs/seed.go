package eggs

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

// The default eggs are Pterodactyl's database/Seeders/eggs (MIT licensed,
// see NOTICE), one folder per nest.
//
//go:embed all:seed
var seedFiles embed.FS

// SeedAuthor marks the nests the seeder owns, as in NestSeeder.
const SeedAuthor = "support@pterodactyl.io"

var seedNests = []struct{ Name, Dir, Description string }{
	{"Minecraft", "minecraft", "Minecraft - the classic game from Mojang. With support for Vanilla MC, Spigot, and many others!"},
	{"Source Engine", "source-engine", "Includes support for most Source Dedicated Server games."},
	{"Voice Servers", "voice-servers", "Voice servers such as Mumble and Teamspeak 3."},
	{"Rust", "rust", "Rust - A game where you must fight to survive."},
}

// SeedResult counts what Seed did.
type SeedResult struct {
	NestsCreated, EggsCreated, EggsUpdated int
}

// Seed is Pterodactyl's db:seed (NestSeeder + EggSeeder): it creates the
// default nests if missing, then creates each default egg, or updates it
// from the bundled file when it already exists (matched by author and name).
func Seed(ctx context.Context, db *sqlx.DB) (SeedResult, error) {
	var res SeedResult
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback() //nolint:errcheck
	for _, n := range seedNests {
		var nestID uint32
		err := tx.GetContext(ctx, &nestID, "SELECT id FROM nests WHERE author = ? AND name = ? LIMIT 1", SeedAuthor, n.Name)
		if errors.Is(err, sql.ErrNoRows) {
			now := time.Now()
			r, err := tx.ExecContext(ctx, "INSERT INTO nests (uuid, author, name, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
				uuid.NewString(), SeedAuthor, n.Name, n.Description, now, now)
			if err != nil {
				return res, err
			}
			id, _ := r.LastInsertId()
			nestID = uint32(id)
			res.NestsCreated++
		} else if err != nil {
			return res, err
		}
		entries, err := fs.ReadDir(seedFiles, "seed/"+n.Dir)
		if err != nil {
			return res, err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			raw, err := seedFiles.ReadFile(path.Join("seed", n.Dir, e.Name()))
			if err != nil {
				return res, err
			}
			parsed, err := Parse(raw)
			if err != nil {
				return res, fmt.Errorf("%s: %w", e.Name(), err)
			}
			var eggID uint32
			err = tx.GetContext(ctx, &eggID, "SELECT id FROM eggs WHERE nest_id = ? AND author = ? AND name = ? LIMIT 1", nestID, textValue(parsed["author"]), textValue(parsed["name"]))
			switch {
			case err == nil:
				if err := Update(ctx, tx, eggID, parsed); err != nil {
					return res, fmt.Errorf("%s: %w", e.Name(), err)
				}
				res.EggsUpdated++
			case errors.Is(err, sql.ErrNoRows):
				if _, err := Import(ctx, tx, nestID, parsed); err != nil {
					return res, fmt.Errorf("%s: %w", e.Name(), err)
				}
				res.EggsCreated++
			default:
				return res, err
			}
		}
	}
	return res, tx.Commit()
}
