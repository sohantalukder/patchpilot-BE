package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// ResealArgs re-seals webhook secrets and store credentials still sealed under
// a previous key (docs/ops/key-rotation.md). Scheduled only while a previous
// key is configured; a run left over after the rotation ends does nothing.
type ResealArgs struct{}

// Kind names the job.
func (ResealArgs) Kind() string { return "reseal" }

type resealWorker struct {
	river.WorkerDefaults[ResealArgs]
	pool  *pgxpool.Pool
	hooks *sealing.Sealer
	keys  *sealing.Sealer
	log   *slog.Logger
}

func (w *resealWorker) Work(ctx context.Context, _ *river.Job[ResealArgs]) error {
	return Reseal(ctx, w.pool, w.hooks, w.keys, w.log)
}

type sealedRow struct {
	id, org uuid.UUID
	sealed  []byte
}

// Reseal rewrites, under the current key, every webhook secret (hooks) and
// store credential (keys) still sealed under a previous one, each in its
// organization's tenant context. pool connects as pp_worker. A nil or
// non-rotating sealer is skipped.
func Reseal(ctx context.Context, pool *pgxpool.Pool, hooks, keys *sealing.Sealer, log *slog.Logger) error {
	var errs []error
	if hooks.Rotating() {
		rows, err := workerstore.New(pool).ListSealedWebhookSecrets(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("reseal webhook secrets: %w", err))
		} else {
			list := make([]sealedRow, len(rows))
			for i, r := range rows {
				list[i] = sealedRow{r.ID, r.OrgID, r.SecretSealed}
			}
			errs = append(errs, reseal(ctx, pool, log, "webhook secrets", hooks, list, func(q *workerstore.Queries, r sealedRow, sealed []byte) (int64, error) {
				return q.ResealWebhookSecret(ctx, workerstore.ResealWebhookSecretParams{ID: r.id, Sealed: sealed, Old: r.sealed})
			}))
		}
	}
	if keys.Rotating() {
		rows, err := workerstore.New(pool).ListSealedStoreCredentials(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("reseal store credentials: %w", err))
		} else {
			list := make([]sealedRow, len(rows))
			for i, r := range rows {
				list[i] = sealedRow{r.ID, r.OrgID, r.CredentialSealed}
			}
			errs = append(errs, reseal(ctx, pool, log, "store credentials", keys, list, func(q *workerstore.Queries, r sealedRow, sealed []byte) (int64, error) {
				return q.ResealStoreCredential(ctx, workerstore.ResealStoreCredentialParams{ID: r.id, Sealed: sealed, Old: r.sealed})
			}))
		}
	}
	return errors.Join(errs...)
}

// reseal rewrites each row not sealed under the current key. A row that opens
// under no key is counted and fails the job, so it shows as a failed job; a
// row someone changed meanwhile is left to them.
func reseal(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, use string, s *sealing.Sealer, rows []sealedRow,
	update func(q *workerstore.Queries, r sealedRow, sealed []byte) (int64, error)) error {
	var resealed, changed, unreadable int
	for _, r := range rows {
		if s.Current(r.sealed, r.id) {
			continue
		}
		plain, err := s.Open(r.sealed, r.id)
		if err != nil {
			unreadable++
			continue
		}
		var n int64
		if err := inTenant(ctx, pool, r.org, func(q *workerstore.Queries) error {
			n, err = update(q, r, s.Seal(plain, r.id))
			return err
		}); err != nil {
			return fmt.Errorf("reseal %s: %w", use, err)
		}
		if n == 1 {
			resealed++
		} else {
			changed++
		}
	}
	log.InfoContext(ctx, "reseal", "use", use, "rows", len(rows), "resealed", resealed, "changed_meanwhile", changed, "unreadable", unreadable)
	if unreadable > 0 {
		return fmt.Errorf("reseal %s: %d values open under no configured key", use, unreadable)
	}
	return nil
}
