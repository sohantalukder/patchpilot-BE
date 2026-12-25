// Package worker runs PatchPilot's background jobs on River (ADR-0006):
// artifact verification (ADR-0013) and telemetry rollups, guardrails and
// retention (ADR-0017). Jobs are idempotent: each one re-reads the current
// state and only acts when that state still calls for it. Nothing here runs
// customer code.
package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/platform/jobs"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// New returns a River client that runs every PatchPilot job. pool must
// connect as pp_worker; store holds the worker's storage credential.
func New(pool *pgxpool.Pool, store *objstore.Store, log *slog.Logger) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	aj := artifactJobs{pool: pool, store: store, log: log}
	river.AddWorker(workers, &verifyWorker{artifactJobs: aj})
	river.AddWorker(workers, &expireWorker{artifactJobs: aj})
	tj := telemetryJobs{pool: pool, log: log, now: time.Now}
	river.AddWorker(workers, &rollupWorker{telemetryJobs: tj})
	river.AddWorker(workers, &retentionWorker{telemetryJobs: tj})
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Schema: jobs.Schema, Logger: log, MaxAttempts: jobs.MaxAttempts, Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{
			periodic(time.Minute, RollupArgs{}),
			periodic(24*time.Hour, RetentionArgs{}),
		},
		// Each running verification spools up to artifacts.MaxBundleBytes to a
		// temp file; deployments size /tmp for MaxWorkers of them (160 MiB).
		Queues: map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 2}},
	})
	if err != nil {
		return nil, fmt.Errorf("river client: %w", err)
	}
	return c, nil
}

// periodic schedules args every interval, from start, with at most one such job waiting or running.
func periodic(every time.Duration, args river.JobArgs) *river.PeriodicJob {
	opts := &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled,
	}}}
	return river.NewPeriodicJob(river.PeriodicInterval(every), func() (river.JobArgs, *river.InsertOpts) { return args, opts },
		&river.PeriodicJobOpts{RunOnStart: true})
}

// inTenant runs fn in a transaction whose tenant context is orgID, so RLS
// limits the worker to that organization's rows.
func inTenant(ctx context.Context, pool *pgxpool.Pool, orgID uuid.UUID, fn func(q *workerstore.Queries) error) error {
	return db.InTenantTx(ctx, pool, orgID, func(tx pgx.Tx) error { return fn(workerstore.New(tx)) })
}
