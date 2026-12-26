package worker

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// storeVerifyWorker proves a saved key works with one read-only store call:
// Play lists the app's tracks, App Store Connect finds the app by bundle ID.
type storeVerifyWorker struct {
	river.WorkerDefaults[storerelease.VerifyArgs]
	storeJobs
}

func (w *storeVerifyWorker) Work(ctx context.Context, job *river.Job[storerelease.VerifyArgs]) error {
	org := job.Args.OrgID
	c, err := w.open(ctx, org, func(q *workerstore.Queries) (workerstore.GetStoreConnectionForJobRow, error) {
		return q.GetStoreConnectionForJob(ctx, workerstore.GetStoreConnectionForJobParams{OrgID: org, ID: job.Args.ConnectionID})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the key was removed
	}
	if err == nil {
		err = w.call(ctx, c)
	}
	return w.record(ctx, job.Attempt, job.MaxAttempts, c, err)
}

// call makes the read-only call that proves access.
func (j storeJobs) call(ctx context.Context, c connection) error {
	if c.Kind == storerelease.KindPlay {
		p, err := j.store.Clients.OpenPlay(ctx, c.plain)
		if err != nil {
			return err
		}
		_, err = p.Tracks(ctx, c.StoreID)
		return err
	}
	a, err := j.store.Clients.OpenAppStore(c.plain)
	if err != nil {
		return err
	}
	_, err = a.AppID(ctx, c.StoreID)
	return err
}

// record keeps a check's outcome on the connection: ok, or failing with a
// message the customer can act on. A hiccup is retried first; only the last
// attempt records it.
func (j storeJobs) record(ctx context.Context, attempt, maxAttempts int, c connection, callErr error) error {
	if callErr != nil && c.ID == uuid.Nil {
		return callErr // loading failed; nothing to record on
	}
	if callErr != nil && !final(callErr) && attempt < maxAttempts {
		return callErr
	}
	p := workerstore.RecordStoreConnectionCheckParams{OrgID: c.org, ID: c.ID, CredentialSetAt: c.CredentialSetAt, Status: "ok"}
	if callErr != nil {
		p.Status, p.LastError = "failing", optText(safeMessage(callErr))
	}
	err := inTenant(ctx, j.pool, c.org, func(q *workerstore.Queries) error { return q.RecordStoreConnectionCheck(ctx, p) })
	if err != nil {
		return fmt.Errorf("record store check: %w", err)
	}
	return nil
}
