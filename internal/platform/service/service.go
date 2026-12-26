// Package service runs a long-lived PatchPilot binary: validated config,
// redacting logger, database pool, baseline HTTP server and graceful shutdown.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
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
	"github.com/sohantalukder/patchpilot/internal/platform/metrics"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
)

// Runtime is what Main hands to a binary's mount function.
type Runtime struct {
	Config config.Config
	Log    *slog.Logger
	Pool   *pgxpool.Pool
	Health httpx.Health
	// Ops keeps request logs, app logs and crashes (ADR-0022); nil when DEBUG_CAPTURE=off.
	Ops    *opslog.Sink
	Getenv func(string) string
	// Metrics is the binary's registry; collectors a binary adds appear on its
	// private /metrics listener (METRICS_ADDR).
	Metrics *metrics.Metrics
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

	sink, err := opsSink(pool, name, cfg.Env, os.Getenv("DEBUG_CAPTURE"))
	if err != nil {
		return err
	}
	if sink != nil {
		log = slog.New(opslog.Tee(log.Handler(), sink, httpx.RequestID))
	}
	router := httpx.NewRouter(log, sink)
	met := metrics.New(name)
	met.RegisterPool(name, pool)
	router.Use(met.Middleware)
	metricsAddr := os.Getenv("METRICS_ADDR")
	if metricsAddr != "" {
		if _, _, err := net.SplitHostPort(metricsAddr); err != nil {
			return fmt.Errorf("invalid configuration: METRICS_ADDR must be host:port: %w", err)
		}
	}
	starts, stops := []func(context.Context) error{sink.Start}, []func(context.Context) error{}
	rt := Runtime{Config: cfg, Log: log, Pool: pool, Health: httpx.Health{Log: log, Ready: pool}, Ops: sink, Getenv: os.Getenv, Metrics: met,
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
	if metricsAddr != "" {
		go func() {
			if err := met.Serve(ctx, metricsAddr, log); err != nil {
				log.Error("metrics listener stopped", "error", err)
			}
		}()
	}
	log.Info("starting", "env", string(cfg.Env))
	err = httpx.Serve(ctx, httpx.NewServer(cfg.HTTPAddr, router, log), log)
	stopCtx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	for _, stop := range stops {
		err = errors.Join(err, stop(stopCtx))
	}
	// Last, so the shutdown's own log lines are kept too.
	return errors.Join(err, sink.Stop(stopCtx))
}

// opsSink reads DEBUG_CAPTURE: "full" keeps bodies, "metadata" doesn't, "off"
// keeps nothing. Unset means full, except delivery-api in production, whose
// device checks are the busiest path (ADR-0022 §5).
func opsSink(pool *pgxpool.Pool, name string, env config.Env, mode string) (*opslog.Sink, error) {
	switch mode {
	case "full":
		return opslog.New(pool, name, true, os.Stderr), nil
	case "metadata":
		return opslog.New(pool, name, false, os.Stderr), nil
	case "off":
		return nil, nil
	case "":
		return opslog.New(pool, name, !(env == config.Production && name == "delivery-api"), os.Stderr), nil
	default:
		return nil, fmt.Errorf("invalid configuration: DEBUG_CAPTURE must be full, metadata or off")
	}
}

// stopTimeout bounds how long background work may take to finish on shutdown.
const stopTimeout = 20 * time.Second
