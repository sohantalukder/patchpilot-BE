package worker

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// AppPurgeArgs purges apps whose 30-day grace period is over (ADR-0040).
type AppPurgeArgs struct{}

// Kind names the job.
func (AppPurgeArgs) Kind() string { return "app_purge" }

type appPurgeWorker struct {
	river.WorkerDefaults[AppPurgeArgs]
	pool    *pgxpool.Pool
	store   *objstore.Store
	monitor *objstore.Store
	log     *slog.Logger
}

func (w *appPurgeWorker) Work(ctx context.Context, _ *river.Job[AppPurgeArgs]) error {
	_, err := PurgeApps(ctx, w.pool, w.store, w.monitor, w.log)
	return err
}

// PurgeApps purges up to 10 apps past their grace period and returns how many.
// For each, it deletes the app's stored files, keeping verified bytes another
// app of the organization still uses, then every row of the app in one
// transaction (purge_app). A failure leaves the app for the next run. pool must
// connect as pp_worker.
func PurgeApps(ctx context.Context, pool *pgxpool.Pool, store, monitorStore *objstore.Store, log *slog.Logger) (int, error) {
	due, err := workerstore.New(pool).DueAppDeletions(ctx)
	if err != nil {
		return 0, fmt.Errorf("due app deletions: %w", err)
	}
	for i, app := range due {
		var keys []workerstore.AppArtifactKeysRow
		if err := db.InTenantTx(ctx, pool, app.OrgID, func(tx pgx.Tx) error {
			keys, err = workerstore.New(tx).AppArtifactKeys(ctx, workerstore.AppArtifactKeysParams{OrgID: app.OrgID, AppID: app.ID})
			return err
		}); err != nil {
			return i, fmt.Errorf("artifact keys of app %s: %w", app.ID, err)
		}
		for _, k := range keys {
			if err := store.DeleteStaged(ctx, artifacts.StagingKey(app.OrgID, k.ID)); err != nil {
				return i, err
			}
			if !k.Shared {
				if err := store.DeleteVerified(ctx, artifacts.VerifiedKey(app.OrgID, k.Sha256)); err != nil {
					return i, err
				}
			}
		}
		one := uuid.NullUUID{UUID: app.ID, Valid: true}
		if err := errors.Join(purgeSymbolFiles(ctx, pool, store, monitorStore, app.OrgID, one),
			purgeScreenshots(ctx, pool, monitorStore, app.OrgID, one)); err != nil {
			return i, err
		}
		if err := db.InTenantTx(ctx, pool, app.OrgID, func(tx pgx.Tx) error {
			return workerstore.New(tx).PurgeApp(ctx, workerstore.PurgeAppParams{OrgID: app.OrgID, AppID: app.ID})
		}); err != nil {
			return i, fmt.Errorf("purge app %s: %w", app.ID, err)
		}
		log.InfoContext(ctx, "app purged", "org_id", app.OrgID, "app_id", app.ID)
	}
	return len(due), nil
}
