// Command phoenix runs the Phoenix panel.
//
//	phoenix serve     start the web server (runs pending migrations first)
//	phoenix migrate   create or adopt the database schema and exit
//	phoenix version   print the version
//
// plus the management commands in commands.go (user:make, environment:setup
// and so on; Pterodactyl's "p:" prefix is accepted too). Run `phoenix help`.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/config"
	"github.com/sylphiras/phoenix-panel/internal/database"
	"github.com/sylphiras/phoenix-panel/internal/eggs"
	"github.com/sylphiras/phoenix-panel/internal/server"
	"github.com/sylphiras/phoenix-panel/internal/version"

	"github.com/jmoiron/sqlx"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "phoenix:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("phoenix", flag.ContinueOnError)
	envFile := fs.String("env", ".env", "path to the .env file (a Pterodactyl .env works as is)")
	debug := fs.Bool("debug", false, "enable debug logging")
	fs.Usage = func() {
		w := fs.Output()
		fmt.Fprintln(w, "Usage: phoenix [-env file] <command> [command flags]")
		fmt.Fprintln(w, "\nCommands:")
		fmt.Fprintf(w, "  %-22s %s\n", "serve", "run migrations and start the web server")
		fmt.Fprintf(w, "  %-22s %s\n", "migrate", "create or adopt the database schema")
		fmt.Fprintf(w, "  %-22s %s\n", "version", "print the version")
		for _, c := range commands {
			fmt.Fprintf(w, "  %-22s %s\n", c.name, c.help)
		}
		fmt.Fprintln(w, "\nRun `phoenix <command> -h` for a command's flags.\n\nGlobal flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}

	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if c := findCommand(fs.Arg(0)); c != nil {
		return c.run(ctx, &globals{envFile: *envFile}, fs.Args()[1:])
	}
	switch cmd := fs.Arg(0); cmd {
	case "help", "-h", "--help":
		fs.Usage()
		return nil
	case "version":
		fmt.Printf("phoenix %s (%s)\n", version.Version, version.Commit)
		return nil
	case "migrate":
		cfg, err := config.Load(*envFile)
		if err != nil {
			return err
		}
		return migrate(ctx, cfg, log)
	case "serve", "":
		cfg, err := config.Load(*envFile)
		if err != nil {
			return err
		}
		if err := migrate(ctx, cfg, log); err != nil {
			return err
		}
		return serve(ctx, cfg, log)
	default:
		fs.Usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func migrate(ctx context.Context, cfg *config.Config, log *slog.Logger) error {
	db, err := sqlx.Open("mysql", cfg.DB.DSN(true))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("connecting to database: %w", err)
	}
	status, err := database.Migrate(ctx, db, log)
	if err != nil {
		return err
	}
	log.Info("database ready", "existing_pterodactyl", status.ExistingPterodactyl, "applied", len(status.Applied))
	// A database Phoenix just created gets Pterodactyl's default nests and
	// eggs, as `php artisan migrate --seed` does on a new panel.
	if slices.Contains(status.Applied, database.BaselineVersion) {
		res, err := eggs.Seed(ctx, db)
		if err != nil {
			return fmt.Errorf("adding the default eggs: %w", err)
		}
		log.Info("added the default nests and eggs", "nests", res.NestsCreated, "eggs", res.EggsCreated)
	}
	return nil
}

func serve(ctx context.Context, cfg *config.Config, log *slog.Logger) error {
	db, err := database.Open(ctx, cfg.DB)
	if err != nil {
		return err
	}
	defer db.Close()

	app := server.New(cfg, db, log)
	go app.Background(ctx)
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("phoenix listening", "addr", cfg.Listen, "version", version.Version)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}
