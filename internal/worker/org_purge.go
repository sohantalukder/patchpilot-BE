package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/domain/tickets"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// OrgPurgeArgs purges organizations whose 30-day grace period is over (ADR-0038).
type OrgPurgeArgs struct{}

// Kind names the job.
func (OrgPurgeArgs) Kind() string { return "organization_purge" }

type orgPurgeWorker struct {
	river.WorkerDefaults[OrgPurgeArgs]
	pool    *pgxpool.Pool
	store   *objstore.Store
	monitor *objstore.Store
	log     *slog.Logger
}

func (w *orgPurgeWorker) Work(ctx context.Context, _ *river.Job[OrgPurgeArgs]) error {
	_, err := PurgeOrganizations(ctx, w.pool, w.store, w.monitor, w.log)
	return err
}

// PurgeOrganizations purges up to 10 organizations past their grace period and
// returns how many. For each, it deletes the stored files the database lists,
// then every row in one transaction (purge_organization); a failure leaves the
// organization for the next run. pool must connect as pp_worker.
func PurgeOrganizations(ctx context.Context, pool *pgxpool.Pool, store, monitorStore *objstore.Store, log *slog.Logger) (int, error) {
	due, err := workerstore.New(pool).DueOrganizationDeletions(ctx)
	if err != nil {
		return 0, fmt.Errorf("due organization deletions: %w", err)
	}
	for i, org := range due {
		if err := purgeFiles(ctx, pool, store, org); err != nil {
			return i, err
		}
		if err := errors.Join(purgeSymbolFiles(ctx, pool, store, monitorStore, org, uuid.NullUUID{}),
			purgeScreenshots(ctx, pool, monitorStore, org, uuid.NullUUID{})); err != nil {
			return i, err
		}
		if err := db.InTenantTx(ctx, pool, org, func(tx pgx.Tx) error {
			return workerstore.New(tx).PurgeOrganization(ctx, org)
		}); err != nil {
			return i, fmt.Errorf("purge organization %s: %w", org, err)
		}
		log.InfoContext(ctx, "organization purged", "org_id", org)
	}
	return len(due), nil
}

// purgeFiles deletes an organization's artifact uploads and verified bytes and
// its ticket attachments, by the keys its rows name. Missing files are fine.
func purgeFiles(ctx context.Context, pool *pgxpool.Pool, store *objstore.Store, org uuid.UUID) error {
	var keys struct{ staged, verified []string }
	err := db.InTenantTx(ctx, pool, org, func(tx pgx.Tx) error {
		q := workerstore.New(tx)
		arts, err := q.OrganizationArtifactKeys(ctx, org)
		if err != nil {
			return fmt.Errorf("artifact keys: %w", err)
		}
		for _, a := range arts {
			keys.staged = append(keys.staged, artifacts.StagingKey(org, a.ID))
			if a.Sha256 != "" {
				keys.verified = append(keys.verified, artifacts.VerifiedKey(org, a.Sha256))
			}
		}
		ids, err := q.OrganizationAttachmentIDs(ctx, org)
		if err != nil {
			return fmt.Errorf("attachment ids: %w", err)
		}
		for _, id := range ids {
			keys.staged = append(keys.staged, tickets.StagingKey(org, id))
			keys.verified = append(keys.verified, tickets.VerifiedKey(org, id))
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, k := range keys.staged {
		if err := store.DeleteStaged(ctx, k); err != nil {
			return err
		}
	}
	for _, k := range keys.verified {
		if err := store.DeleteVerified(ctx, k); err != nil {
			return err
		}
	}
	return nil
}
