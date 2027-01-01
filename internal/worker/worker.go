// Package worker runs PatchPilot's background jobs on River (ADR-0006):
// artifact verification (ADR-0013), telemetry rollups, guardrails and
// retention (ADR-0017), the usage ledger and billing events (ADR-0019),
// alert webhooks and emails (ADR-0026), store release syncs and actions
// (ADR-0031) and monitors with their Slack posts (ADR-0048).
// Jobs are idempotent: each one re-reads the current state and only acts
// when that state still calls for it; store_execute claims its action first
// and runs it at most once. Nothing here runs customer code.
package worker

import (
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"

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

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/platform/jobs"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// New returns a River client that runs every PatchPilot job. pool must
// connect as pp_worker; store holds the worker's storage credential; pay is
// the Paddle adapter for reconciliation (nil: reconciliation is skipped);
// hooks delivers alert webhooks (no Secrets: not scheduled); alerts emails
// them to members who chose so (no Mail: not scheduled); mail sends contact-form
// confirmations and replies (ADR-0033; off without Mail or ConfirmURL); stores runs the
// store jobs (no Keys: not registered); ops keeps job panics (nil: not kept).
func New(pool *pgxpool.Pool, store, monitorStore *objstore.Store, pay *billing.Paddle, hooks Webhooks, alerts EmailAlerts, mail ContactMail, stores Store, log *slog.Logger, ops *opslog.Sink) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	aj := artifactJobs{pool: pool, store: store, log: log}
	river.AddWorker(workers, &verifyWorker{artifactJobs: aj})
	river.AddWorker(workers, &expireWorker{artifactJobs: aj})
	river.AddWorker(workers, &attachmentWorker{artifactJobs: aj})
	tj := telemetryJobs{pool: pool, log: log, now: time.Now}
	river.AddWorker(workers, &rollupWorker{telemetryJobs: tj})
	river.AddWorker(workers, &retentionWorker{telemetryJobs: tj})
	bj := billingJobs{pool: pool, pay: pay, log: log}
	river.AddWorker(workers, &eventWorker{billingJobs: bj})
	river.AddWorker(workers, &sweepWorker{billingJobs: bj})
	river.AddWorker(workers, &reconcileWorker{billingJobs: bj})
	river.AddWorker(workers, &opsRetentionWorker{pool: pool, log: log})
	river.AddWorker(workers, &contactRetentionWorker{pool: pool, log: log})
	river.AddWorker(workers, &orgPurgeWorker{pool: pool, store: store, monitor: monitorStore, log: log})
	river.AddWorker(workers, &appPurgeWorker{pool: pool, store: store, monitor: monitorStore, log: log})
	mj := monitorJobs{pool: pool, log: log, lookups: NewLookups(monitorStore)}
	river.AddWorker(workers, &symbolWorker{pool: pool, staging: store, monitor: monitorStore})
	river.AddWorker(workers, &monitorInboxWorker{monitorJobs: mj})
	river.AddWorker(workers, &monitorDeletionsWorker{monitorJobs: mj})
	river.AddWorker(workers, &monitorRetentionWorker{monitorJobs: mj})
	river.AddWorker(workers, &screenshotWorker{pool: pool, monitor: monitorStore, log: log})
	river.AddWorker(workers, &monitorAlertsWorker{pool: pool, log: log})
	river.AddWorker(workers, &releaseHealthWorker{pool: pool, log: log})
	periodicJobs := []*river.PeriodicJob{
		periodic(time.Minute, RollupArgs{}),
		periodic(24*time.Hour, RetentionArgs{}),
		periodic(time.Minute, BillingSweepArgs{}),
		periodic(24*time.Hour, BillingReconcileArgs{}),
		periodic(24*time.Hour, OpsRetentionArgs{}),
		periodic(24*time.Hour, ContactRetentionArgs{}),
		periodic(24*time.Hour, OrgPurgeArgs{}),
		periodic(24*time.Hour, AppPurgeArgs{}),
		periodic(5*time.Second, MonitorInboxArgs{}),
		periodic(time.Minute, MonitorDeletionsArgs{}),
		periodic(24*time.Hour, MonitorRetentionArgs{}),
		periodic(10*time.Second, monitor.ScreenshotsArgs{}),
		periodic(time.Minute, MonitorAlertsArgs{}),
		periodic(time.Minute, ReleaseHealthArgs{}),
	}
	if hooks.Secrets != nil {
		river.AddWorker(workers, &webhookDispatchWorker{pool: pool, hooks: hooks, log: log})
		river.AddWorker(workers, &webhookRetentionWorker{pool: pool})
		river.AddWorker(workers, &slackDispatchWorker{pool: pool, hooks: hooks, alerts: alerts, log: log})
		periodicJobs = append(periodicJobs, periodic(5*time.Second, WebhookDispatchArgs{}), periodic(24*time.Hour, WebhookRetentionArgs{}),
			periodic(5*time.Second, SlackDispatchArgs{}))
	}
	if alerts.Mail != nil {
		river.AddWorker(workers, &emailAlertWorker{pool: pool, alerts: alerts, log: log})
		periodicJobs = append(periodicJobs, periodic(5*time.Second, EmailAlertDispatchArgs{}))
	}
	if mail.enabled() {
		river.AddWorker(workers, &contactConfirmWorker{pool: pool, mail: mail})
		river.AddWorker(workers, &contactReplyWorker{pool: pool, mail: mail})
	}
	river.AddWorker(workers, &resealWorker{pool: pool, hooks: hooks.Secrets, keys: stores.Keys, log: log})
	if hooks.Secrets.Rotating() || stores.Keys.Rotating() {
		periodicJobs = append(periodicJobs, periodic(time.Hour, ResealArgs{}))
	}
	// One monitoring worker at a time: new issue numbers are max+1 per app.
	queues := map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 2}, webhookQueue: {MaxWorkers: 1}, monitorQueue: {MaxWorkers: 1}}
	if stores.Keys != nil {
		sj := storeJobs{pool: pool, store: stores, log: log}
		river.AddWorker(workers, &storeVerifyWorker{storeJobs: sj})
		river.AddWorker(workers, &storeSyncWorker{storeJobs: sj})
		river.AddWorker(workers, &storeExecuteWorker{storeJobs: sj})
		river.AddWorker(workers, &storeSyncAllWorker{storeJobs: sj})
		periodicJobs = append(periodicJobs, periodic(30*time.Minute, StoreSyncAllArgs{}))
		queues[storerelease.Queue] = river.QueueConfig{MaxWorkers: 2}
	}
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Schema: jobs.Schema, Logger: log, MaxAttempts: jobs.MaxAttempts, Workers: workers, ErrorHandler: panicRecorder{ops: ops},
		PeriodicJobs: periodicJobs,
		// Jobs time out after River's default minute, so one still running
		// after rescueAfter belongs to a worker that died; it is retried.
		RescueStuckJobsAfter: rescueAfter,
		// Each running verification spools up to artifacts.MaxBundleBytes to a
		// temp file; deployments size /tmp for MaxWorkers of them (160 MiB).
		// One webhook dispatcher at a time; it sends its batch in parallel.
		// Two store jobs at a time, each a few store calls.
		Queues: queues,
	})
	if err != nil {
		return nil, fmt.Errorf("river client: %w", err)
	}
	return c, nil
}

// rescueAfter is how long a job may stay running before River retries it.
const rescueAfter = 5 * time.Minute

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
