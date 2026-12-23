// Command migrate applies the embedded Goose migrations as the schema owner role.
//
// Usage: migrate up|down|status
//
// It reads APP_ENV and MIGRATION_DATABASE_URL. Down migrations are refused
// outside development and test so they can never drop customer data in production.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/sohantalukder/patchpilot/db/migrations"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: migrate up|down|status")
	}
	cmd := args[0]
	cfg, err := config.Load(os.Getenv, config.Spec{DatabaseURLVar: "MIGRATION_DATABASE_URL"})
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	if err := allowed(cmd, cfg.Env); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	switch cmd {
	case "up":
		return goose.UpContext(ctx, db, ".")
	case "down":
		return goose.DownContext(ctx, db, ".")
	default:
		return goose.StatusContext(ctx, db, ".")
	}
}

func allowed(cmd string, env config.Env) error {
	switch cmd {
	case "up", "status":
		return nil
	case "down":
		if env.LocalOnly() {
			return nil
		}
		return fmt.Errorf("down migrations are refused in %s; write a forward migration instead", env)
	default:
		return fmt.Errorf("unknown command %q (want up, down or status)", cmd)
	}
}
