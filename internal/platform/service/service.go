// Package service runs a long-lived PatchPilot binary: validated config,
// redacting logger, database pool, baseline HTTP server and graceful shutdown.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/logging"
)

// Runtime is what Main hands to a binary's mount function.
type Runtime struct {
	Config config.Config
	Log    *slog.Logger
	Pool   *pgxpool.Pool
	Health httpx.Health
	Getenv func(string) string
	// Background registers work that runs beside the HTTP server: start is
	// called once the database answers, stop after the server has shut down
	// and before the pool closes.
	Background func(start, stop func(context.Context) error)
}

// Mount registers a binary's routes on the baseline router. An error (for
// example invalid surface-specific configuration) stops the process.
type Mount func(r chi.Router, rt Runtime) error

// Main runs the named service and exits non-zero on any startup or serve error.
func Main(name string, spec config.Spec, mount Mount) {
	if err := run(name, spec, mount); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}

func run(name string, spec config.Spec, mount Mount) error {
	cfg, err := config.Load(os.Getenv, spec)
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	log := logging.New(os.Stdout, cfg.LogLevel, name)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Mount before touching the network, so configuration errors surface first.
	pool, err := db.Open(ctx, cfg.DatabaseURL, name)
	if err != nil {
		return err
	}
	defer pool.Close()

	router := httpx.NewRouter(log)
	var starts, stops []func(context.Context) error
	rt := Runtime{Config: cfg, Log: log, Pool: pool, Health: httpx.Health{Log: log, Ready: pool}, Getenv: os.Getenv,
		Background: func(start, stop func(context.Context) error) {
			starts, stops = append(starts, start), append(stops, stop)
		}}
	if err := mount(router, rt); err != nil {
		return err
	}
	if err := db.Ping(ctx, pool); err != nil {
		return err
	}
	for _, start := range starts {
		if err := start(ctx); err != nil {
			return err
		}
	}
	log.Info("starting", "env", string(cfg.Env))
	err = httpx.Serve(ctx, httpx.NewServer(cfg.HTTPAddr, router, log), log)
	stopCtx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	for _, stop := range stops {
		err = errors.Join(err, stop(stopCtx))
	}
	return err
}

// stopTimeout bounds how long background work may take to finish on shutdown.
const stopTimeout = 20 * time.Second
