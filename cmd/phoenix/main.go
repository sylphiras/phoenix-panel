// Command phoenix runs the Phoenix panel.
//
//	phoenix serve     start the web server (runs pending migrations first)
//	phoenix migrate   create or adopt the database schema and exit
//	phoenix version   print the version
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
	"syscall"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/config"
	"github.com/sylphiras/phoenix-panel/internal/database"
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
		fmt.Fprintln(fs.Output(), "Usage: phoenix [flags] <serve|migrate|version>")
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

	switch cmd := fs.Arg(0); cmd {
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
