package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// EventRetention is how long raw events are kept after receipt. The worker's
// delete policy in migration 00011 says the same 90 days.
const EventRetention = 90 * 24 * time.Hour

// rollupDaysPerRun bounds one rollup job; the next run picks up the rest.
const rollupDaysPerRun = 500

// RollupArgs recomputes dirty app-days (ADR-0017 §5) and applies guardrails (§8).
type RollupArgs struct{}

// Kind names the job.
func (RollupArgs) Kind() string { return "telemetry_rollup" }

// RetentionArgs deletes raw events past retention (ADR-0017 §9).
type RetentionArgs struct{}

// Kind names the job.
func (RetentionArgs) Kind() string { return "telemetry_retention" }

type telemetryJobs struct {
	pool *pgxpool.Pool
	log  *slog.Logger
	now  func() time.Time
}

type rollupWorker struct {
	river.WorkerDefaults[RollupArgs]
	telemetryJobs
}

func (w *rollupWorker) Work(ctx context.Context, job *river.Job[RollupArgs]) error {
	_, err := w.rollup(ctx, "job-"+strconv.FormatInt(job.ID, 10))
	return err
}

// Rollup recomputes up to 500 dirty app-days now and returns how many it did.
// pool must connect as pp_worker; ref names the run in audit events. The
// periodic job calls the same code; tests and the load test call it directly.
func Rollup(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, ref string) (int, error) {
	return (&rollupWorker{telemetryJobs: telemetryJobs{pool: pool, log: log, now: time.Now}}).rollup(ctx, ref)
}

func (w *rollupWorker) rollup(ctx context.Context, ref string) (int, error) {
	for i := range rollupDaysPerRun {
		day, ok, err := w.rollupOne(ctx, ref)
		if err != nil || !ok {
			return i, err
		}
		if err := w.platformDay(ctx, day); err != nil {
			return i, err
		}
	}
	return rollupDaysPerRun, nil
}

// rollupOne claims one dirty app-day and recomputes it from raw events in one
// transaction, so a crash leaves the day dirty. It reports false when nothing is dirty.
func (w *rollupWorker) rollupOne(ctx context.Context, ref string) (pgtype.Date, bool, error) {
	var claimed workerstore.ClaimDirtyDayRow
	found := false
	err := pgx.BeginTxFunc(ctx, w.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := workerstore.New(tx)
		var err error
		claimed, err = q.ClaimDirtyDay(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("claim dirty day: %w", err)
		}
		found = true
		if _, err := tx.Exec(ctx, "SELECT set_config('app.org_id', $1, true)", claimed.OrgID.String()); err != nil {
			return fmt.Errorf("set tenant context: %w", err)
		}
		// Raw events of an older day may already be partly deleted; its rollup stays as it is.
		if recomputable(claimed.Day.Time, w.now()) {
			if err := recompute(ctx, q, claimed); err != nil {
				return err
			}
			if err := w.guard(ctx, q, claimed, ref); err != nil {
				return err
			}
			if err := quotaAlerts(ctx, q, claimed.OrgID, w.now()); err != nil {
				return err
			}
		}
		return q.DeleteDirtyDay(ctx, workerstore.DeleteDirtyDayParams(claimed))
	})
	return claimed.Day, found, err
}

// recomputable reports whether day's raw events are all still kept: events of
// a day arrive on it or up to 7 days later and are kept 90 days after receipt.
func recomputable(day, now time.Time) bool {
	return day.Add(EventRetention).After(now)
}

func recompute(ctx context.Context, q *workerstore.Queries, d workerstore.ClaimDirtyDayRow) error {
	if err := q.DeleteDayInstalls(ctx, workerstore.DeleteDayInstallsParams(d)); err != nil {
		return fmt.Errorf("delete installs: %w", err)
	}
	if err := q.InsertDayInstalls(ctx, workerstore.InsertDayInstallsParams(d)); err != nil {
		return fmt.Errorf("insert installs: %w", err)
	}
	// The ledger only grows: a recompute adds activations not seen before and never removes one.
	if err := q.InsertDayLedger(ctx, workerstore.InsertDayLedgerParams(d)); err != nil {
		return fmt.Errorf("insert ledger: %w", err)
	}
	if err := q.DeleteDayRuntimes(ctx, workerstore.DeleteDayRuntimesParams(d)); err != nil {
		return fmt.Errorf("delete runtimes: %w", err)
	}
	if err := q.InsertDayRuntimes(ctx, workerstore.InsertDayRuntimesParams(d)); err != nil {
		return fmt.Errorf("insert runtimes: %w", err)
	}
	if err := q.DeleteDayDimensions(ctx, workerstore.DeleteDayDimensionsParams(d)); err != nil {
		return fmt.Errorf("delete dimensions: %w", err)
	}
	if err := q.InsertDayDimensions(ctx, workerstore.InsertDayDimensionsParams(d)); err != nil {
		return fmt.Errorf("insert dimensions: %w", err)
	}
	if err := q.DeleteDayErrors(ctx, workerstore.DeleteDayErrorsParams(d)); err != nil {
		return fmt.Errorf("delete errors: %w", err)
	}
	if err := q.InsertDayErrors(ctx, workerstore.InsertDayErrorsParams(d)); err != nil {
		return fmt.Errorf("insert errors: %w", err)
	}
	if err := q.DeleteDayFunnel(ctx, workerstore.DeleteDayFunnelParams(d)); err != nil {
		return fmt.Errorf("delete funnel: %w", err)
	}
	if err := q.InsertDayFunnel(ctx, workerstore.InsertDayFunnelParams(d)); err != nil {
		return fmt.Errorf("insert funnel: %w", err)
	}
	if err := q.DeleteDayHours(ctx, workerstore.DeleteDayHoursParams(d)); err != nil {
		return fmt.Errorf("delete hours: %w", err)
	}
	if err := q.InsertDayHours(ctx, workerstore.InsertDayHoursParams(d)); err != nil {
		return fmt.Errorf("insert hours: %w", err)
	}
	if err := q.InsertDayInstallations(ctx, workerstore.InsertDayInstallationsParams(d)); err != nil {
		return fmt.Errorf("insert installations: %w", err)
	}
	if err := q.UpsertReach(ctx, workerstore.UpsertReachParams(d)); err != nil {
		return fmt.Errorf("upsert reach: %w", err)
	}
	return q.TouchAppStatus(ctx, workerstore.TouchAppStatusParams{OrgID: d.OrgID, AppID: d.AppID})
}

// guard pauses the app's active guarded deployments whose update rolls back
// too often since their first published step. It never rolls anything back.
func (w *rollupWorker) guard(ctx context.Context, q *workerstore.Queries, d workerstore.ClaimDirtyDayRow, ref string) error {
	deps, err := q.GuardedDeployments(ctx, workerstore.GuardedDeploymentsParams{OrgID: d.OrgID, AppID: d.AppID})
	if err != nil {
		return fmt.Errorf("guarded deployments: %w", err)
	}
	for _, dep := range deps {
		if !dep.Since.Valid || !dep.UpdateID.Valid {
			continue
		}
		c, err := q.GuardrailCounts(ctx, workerstore.GuardrailCountsParams{OrgID: d.OrgID, AppID: d.AppID, UpdateID: dep.UpdateID.UUID, Since: dep.Since})
		if err != nil {
			return fmt.Errorf("guardrail counts: %w", err)
		}
		if !Tripped(c.Started, c.RolledBack, dep.MinStarts, dep.MaxRollbackBp) {
			continue
		}
		n, err := q.PauseGuardedDeployment(ctx, workerstore.PauseGuardedDeploymentParams{OrgID: d.OrgID, ID: dep.ID})
		if err != nil {
			return fmt.Errorf("pause deployment: %w", err)
		}
		if n == 0 {
			continue
		}
		if err := q.InsertDeploymentAuditEvent(ctx, workerstore.InsertDeploymentAuditEventParams{
			OrgID: d.OrgID, Action: "deployment.auto_pause", RequestID: ref, DeploymentID: dep.ID,
		}); err != nil {
			return fmt.Errorf("audit auto pause: %w", err)
		}
		w.log.WarnContext(ctx, "guardrail paused a deployment", "deployment_id", dep.ID, "started", c.Started, "rolled_back", c.RolledBack)
	}
	return nil
}

// Tripped reports whether a guardrail stops a rollout: enough installations
// started the update and the rollback rate is above the maximum (basis points).
func Tripped(started, rolledBack int64, minStarts, maxRollbackBP int32) bool {
	return started >= int64(minStarts) && rolledBack*10000 > int64(maxRollbackBP)*started
}

// platformDay refreshes the staff totals for one day, outside any tenant context.
func (w *rollupWorker) platformDay(ctx context.Context, day pgtype.Date) error {
	if err := workerstore.New(w.pool).UpsertPlatformDay(ctx, day); err != nil {
		return fmt.Errorf("platform day: %w", err)
	}
	return nil
}

type retentionWorker struct {
	river.WorkerDefaults[RetentionArgs]
	telemetryJobs
}

func (w *retentionWorker) Work(ctx context.Context, _ *river.Job[RetentionArgs]) error {
	q := workerstore.New(w.pool)
	var total int64
	for {
		n, err := q.DeleteExpiredEvents(ctx)
		if err != nil {
			return fmt.Errorf("delete expired events: %w", err)
		}
		total += n
		if n == 0 {
			break
		}
	}
	if total > 0 {
		w.log.InfoContext(ctx, "deleted expired events", "count", total)
	}
	if _, err := q.DeleteOldHours(ctx); err != nil {
		return fmt.Errorf("delete old hours: %w", err)
	}
	return nil
}
