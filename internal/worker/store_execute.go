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
	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
)

// interrupted is recorded when a job finds its action already executing:
// an earlier attempt died mid-call, so the store may or may not have changed.
const interrupted = "the worker stopped while running this action, so its outcome in the store is unknown; sync to see the store's state"

// storeExecuteWorker runs an approved or permitted store action with the
// saved key, once: it moves the action from approved to executing first, and
// never retries a store call. The outcome is recorded on the action, the
// release row and the audit log (store_action.execute, store_release.<op>).
type storeExecuteWorker struct {
	river.WorkerDefaults[storerelease.ExecuteArgs]
	storeJobs
}

func (w *storeExecuteWorker) Work(ctx context.Context, job *river.Job[storerelease.ExecuteArgs]) error {
	org, id := job.Args.OrgID, job.Args.ActionID
	var claimed workerstore.ClaimStoreActionForWorkerRow
	err := inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
		var err error
		claimed, err = q.ClaimStoreActionForWorker(ctx, workerstore.ClaimStoreActionForWorkerParams{OrgID: org, ID: id})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return w.notClaimed(ctx, job.ID, org, id)
	}
	if err != nil {
		return fmt.Errorf("claim store action: %w", err)
	}
	act, err := storerelease.ParseAction(claimed.Request)
	if err == nil {
		err = w.run(ctx, org, claimed.AppID, act)
	}
	return w.finish(ctx, job.ID, org, id, claimed.AppID, act, err)
}

// notClaimed handles an action that isn't approved for the worker any more:
// done, rejected or expired (nothing to do), or left executing by a dead attempt.
func (w *storeExecuteWorker) notClaimed(ctx context.Context, jobID int64, org, id uuid.UUID) error {
	return inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
		st, err := q.GetStoreActionState(ctx, workerstore.GetStoreActionStateParams{OrgID: org, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (st.State != "executing" || st.Runner != "worker")) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := q.FinishStoreActionW(ctx, workerstore.FinishStoreActionWParams{OrgID: org, ID: id, State: "failed", Result: optText(interrupted)}); err != nil {
			return err
		}
		return auditStore(ctx, q, jobID, org, "store_action.execute", "failure", "store_action", id)
	})
}

// run makes the store change.
func (w *storeExecuteWorker) run(ctx context.Context, org, app uuid.UUID, a storerelease.Action) error {
	c, err := w.open(ctx, org, func(q *workerstore.Queries) (workerstore.GetStoreConnectionForJobRow, error) {
		r, err := q.GetStoreConnectionForApp(ctx, workerstore.GetStoreConnectionForAppParams{OrgID: org, AppID: app, Platform: a.Platform})
		return workerstore.GetStoreConnectionForJobRow(r), err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: the saved key was removed", storerelease.ErrBadCredential)
	}
	if err != nil {
		return err
	}
	if a.Platform == "android" {
		p, err := w.store.Clients.OpenPlay(ctx, c.plain)
		if err != nil {
			return err
		}
		return p.SetRelease(ctx, c.StoreID, a.Track, a.PlayRelease())
	}
	s, err := w.store.Clients.OpenAppStore(c.plain)
	if err != nil {
		return err
	}
	appID, err := s.AppID(ctx, c.StoreID)
	if err != nil {
		return err
	}
	if a.Op == storerelease.OpSubmit {
		return submit(ctx, s, appID, a)
	}
	v, err := findVersion(ctx, s, appID, a.AppVersion)
	if err != nil {
		return err
	}
	_, err = s.SetPhasedRelease(ctx, v.ID, a.PhasedState())
	return err
}

// submit attaches the build to its version, starts a phased release if
// asked, and submits the version for review.
func submit(ctx context.Context, s *appstore.Client, appID string, a storerelease.Action) error {
	b, err := s.FindBuild(ctx, appID, a.AppVersion, a.Build)
	if err != nil {
		return err
	}
	v, err := s.EnsureVersion(ctx, appID, a.AppVersion)
	if err != nil {
		return err
	}
	if err := s.AttachBuild(ctx, v.ID, b.ID); err != nil {
		return err
	}
	if a.Phased {
		if _, err := s.SetPhasedRelease(ctx, v.ID, appstore.PhasedInactive); err != nil {
			return err
		}
	}
	_, err = s.SubmitForReview(ctx, appID, v.ID)
	return err
}

func findVersion(ctx context.Context, s *appstore.Client, appID, version string) (appstore.Version, error) {
	list, err := s.Versions(ctx, appID)
	if err != nil {
		return appstore.Version{}, err
	}
	for _, v := range list {
		if v.VersionString == version {
			return v, nil
		}
	}
	return appstore.Version{}, fmt.Errorf("%w: no App Store version %s", appstore.ErrInvalid, version)
}

// finish records the outcome. A store error fails the action with a safe
// message; it is never retried, since the store may have half-applied it.
func (w *storeExecuteWorker) finish(ctx context.Context, jobID int64, org, id, app uuid.UUID, a storerelease.Action, runErr error) error {
	return inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
		p := workerstore.FinishStoreActionWParams{OrgID: org, ID: id, State: "succeeded"}
		outcome := "success"
		if runErr != nil {
			p.State, p.Result, outcome = "failed", optText(safeMessage(runErr)), "failure"
			w.log.WarnContext(ctx, "store action failed", "action_id", id, "error", safeMessage(runErr))
		}
		if _, err := q.FinishStoreActionW(ctx, p); err != nil {
			return fmt.Errorf("finish store action: %w", err)
		}
		if err := auditStore(ctx, q, jobID, org, "store_action.execute", outcome, "store_action", id); err != nil || runErr != nil {
			return err
		}
		return recordAction(ctx, q, jobID, org, app, a)
	})
}

// recordAction writes what a successful action did to its release rows.
func recordAction(ctx context.Context, q *workerstore.Queries, jobID int64, org, app uuid.UUID, a storerelease.Action) error {
	r := storerelease.ActionRelease(a)
	action := storerelease.AuditAction(a.Op)
	var ids []uuid.UUID
	if a.Platform == "android" && a.AppVersion == "" {
		r.Version = knownVersion(ctx, q, org, app, r, "")
	}
	if r.Build != "" {
		id, _, err := writeRelease(ctx, q, org, app, r, "worker")
		if err != nil {
			return err
		}
		ids = append(ids, id)
		if replaced := storerelease.Supersedes(r.Status); replaced != nil {
			if _, err := q.SupersedeStoreReleasesW(ctx, workerstore.SupersedeStoreReleasesWParams{Source: "worker", OrgID: org, AppID: app,
				Platform: r.Platform, Track: r.Track, KeepBuilds: []string{r.Build}, Statuses: replaced}); err != nil {
				return fmt.Errorf("supersede store releases: %w", err)
			}
		}
	} else {
		var err error
		ids, err = q.UpdateAppStoreVersionReleaseW(ctx, workerstore.UpdateAppStoreVersionReleaseWParams{Status: r.Status,
			PhasedState: optText(r.PhasedState), Source: "worker", OrgID: org, AppID: app, Version: r.Version})
		if err != nil {
			return fmt.Errorf("update store release: %w", err)
		}
	}
	for _, id := range ids {
		if err := auditStore(ctx, q, jobID, org, action, "success", "store_release", id); err != nil {
			return err
		}
	}
	return nil
}
