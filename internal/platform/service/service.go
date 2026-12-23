// Package service runs a long-lived PatchPilot binary: validated config,
// redacting logger, database pool, baseline HTTP server and graceful shutdown.
package service

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/logging"
)

// Mount registers a binary's routes on the baseline router.
type Mount func(r chi.Router, health httpx.Health)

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

	pool, err := db.Connect(ctx, cfg.DatabaseURL, name)
	if err != nil {
		return err
	}
	defer pool.Close()

	log.Info("starting", "env", string(cfg.Env))
	router := httpx.NewRouter(log)
	mount(router, httpx.Health{Log: log, Ready: pool})
	return httpx.Serve(ctx, httpx.NewServer(cfg.HTTPAddr, router, log), log)
}
