package worker

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// StoreSyncAllArgs queues a sync of every saved key, every 30 minutes.
type StoreSyncAllArgs struct{}

// Kind names the job.
func (StoreSyncAllArgs) Kind() string { return "store_sync_all" }

type storeSyncAllWorker struct {
	river.WorkerDefaults[StoreSyncAllArgs]
	storeJobs
}

func (w *storeSyncAllWorker) Work(ctx context.Context, _ *river.Job[StoreSyncAllArgs]) error {
	rows, err := workerstore.New(w.pool).ListStoreConnectionsToSync(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	opts := &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled,
	}}}
	params := make([]river.InsertManyParams, 0, len(rows))
	for _, r := range rows {
		params = append(params, river.InsertManyParams{Args: storerelease.SyncArgs{OrgID: r.OrgID, ConnectionID: r.ID}, InsertOpts: opts})
	}
	client, err := river.ClientFromContextSafely[pgx.Tx](ctx)
	if err != nil {
		return err
	}
	_, err = client.InsertMany(ctx, params)
	return err
}

// storeSyncWorker reads an app platform's releases from its store into
// store_releases (source sync). Only changed rows are written and audited
// (store_release.sync). On Play the read happens in an edit that is then
// deleted, which ends any edit another tool has open (ADR-0031).
type storeSyncWorker struct {
	river.WorkerDefaults[storerelease.SyncArgs]
	storeJobs
}

func (w *storeSyncWorker) Work(ctx context.Context, job *river.Job[storerelease.SyncArgs]) error {
	org := job.Args.OrgID
	c, err := w.open(ctx, org, func(q *workerstore.Queries) (workerstore.GetStoreConnectionForJobRow, error) {
		return q.GetStoreConnectionForJob(ctx, workerstore.GetStoreConnectionForJobParams{OrgID: org, ID: job.Args.ConnectionID})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	var got synced
	if err == nil {
		got, err = w.read(ctx, c)
	}
	if err != nil {
		return w.record(ctx, job.Attempt, job.MaxAttempts, c, err)
	}
	err = inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
		for i, r := range got.releases {
			if r.Version == "" {
				r.Version = knownVersion(ctx, q, org, c.AppID, r, got.names[i])
			}
			id, changed, err := writeRelease(ctx, q, org, c.AppID, r, "sync")
			if err != nil {
				return err
			}
			if changed {
				if err := auditStore(ctx, q, job.ID, org, "store_release.sync", "success", "store_release", id); err != nil {
					return err
				}
			}
		}
		if err := supersedeAbsent(ctx, q, job.ID, org, c.AppID, got); err != nil {
			return err
		}
		return q.MarkStoreSynced(ctx, workerstore.MarkStoreSyncedParams{OrgID: org, ID: c.ID})
	})
	if err != nil {
		return fmt.Errorf("record store sync: %w", err)
	}
	return w.record(ctx, job.Attempt, job.MaxAttempts, c, nil)
}

// synced is what one sync read. names holds each Play release's name, a
// fallback version; tracks are the Play tracks listed, whose rows that Play
// no longer lists are superseded.
type synced struct {
	releases []storerelease.Release
	names    []string
	tracks   []string
}

func (s *synced) add(r storerelease.Release, name string) {
	s.releases, s.names = append(s.releases, r), append(s.names, name)
}

// read lists every release the store has for the app platform. On iOS that
// is the App Store versions with a build; TestFlight rows come from the CLI.
func (j storeJobs) read(ctx context.Context, c connection) (synced, error) {
	var out synced
	if c.Kind == storerelease.KindPlay {
		p, err := j.store.Clients.OpenPlay(ctx, c.plain)
		if err != nil {
			return out, err
		}
		tracks, err := p.Tracks(ctx, c.StoreID)
		if err != nil {
			return out, err
		}
		for _, t := range tracks {
			out.tracks = append(out.tracks, t.Name)
			for _, r := range t.Releases {
				if len(r.VersionCodes) == 0 {
					continue
				}
				rel := storerelease.Release{Platform: "android", Track: t.Name, Build: storerelease.AndroidBuild(r.VersionCodes),
					Status: storerelease.PlayStatus(r.Status), Priority: r.Priority}
				if rel.Status == storerelease.StatusInProgress || rel.Status == storerelease.StatusHalted {
					rel.RolloutFraction = r.UserFraction
				}
				out.add(rel, r.Name)
			}
		}
		return out, nil
	}
	a, err := j.store.Clients.OpenAppStore(c.plain)
	if err != nil {
		return out, err
	}
	appID, err := a.AppID(ctx, c.StoreID)
	if err != nil {
		return out, err
	}
	versions, err := a.Versions(ctx, appID)
	if err != nil {
		return out, err
	}
	for _, v := range versions {
		b, err := a.VersionBuild(ctx, v.ID)
		if err != nil {
			return out, err
		}
		if b == nil || !versionName.MatchString(v.VersionString) || !versionName.MatchString(b.BuildNumber) {
			continue // no build yet: a CLI report keeps its row
		}
		phased, err := a.PhasedRelease(ctx, v.ID)
		if err != nil {
			return out, err
		}
		rel := storerelease.Release{Platform: "ios", Track: storerelease.TrackAppStore, Version: v.VersionString, Build: b.BuildNumber,
			StoreBuildID: b.ID, Status: storerelease.AppStoreStatus(v.State, phased)}
		if reviewState.MatchString(v.State) {
			rel.ReviewState = v.State
		}
		if phased != nil {
			day := min(max(phased.CurrentDayNumber, 0), 7)
			rel.PhasedState, rel.PhasedDay = storerelease.PhasedName(phased.State), &day
		}
		out.add(rel, "")
	}
	return out, nil
}

var (
	versionName = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)
	reviewState = regexp.MustCompile(`^[A-Z_]{1,60}$`)
)

// knownVersion names a Play release, which carries only version codes: the
// version the CLI reported for that build, else the release name when it
// looks like a version, else the version codes.
func knownVersion(ctx context.Context, q *workerstore.Queries, org, app uuid.UUID, r storerelease.Release, name string) string {
	if v, err := q.KnownStoreReleaseVersion(ctx, workerstore.KnownStoreReleaseVersionParams{OrgID: org, AppID: app, Platform: r.Platform, Build: r.Build}); err == nil {
		return v
	}
	if versionName.MatchString(name) {
		return name
	}
	return r.Build
}

// writeRelease upserts a row and reports whether anything changed.
func writeRelease(ctx context.Context, q *workerstore.Queries, org, app uuid.UUID, r storerelease.Release, source string) (uuid.UUID, bool, error) {
	p := workerstore.UpsertStoreReleaseIfChangedParams{OrgID: org, AppID: app, Platform: r.Platform, Version: r.Version, Build: r.Build,
		StoreBuildID: optText(r.StoreBuildID), Track: r.Track, Status: r.Status, PhasedState: optText(r.PhasedState),
		ReviewState: optText(r.ReviewState), Source: source}
	if r.RolloutFraction != 0 {
		p.RolloutFraction = pgtype.Float8{Float64: r.RolloutFraction, Valid: true}
	}
	if r.PhasedDay != nil {
		p.PhasedDay = pgtype.Int2{Int16: int16(*r.PhasedDay), Valid: true}
	}
	if r.Priority != nil {
		p.InAppPriority = pgtype.Int2{Int16: int16(*r.Priority), Valid: true}
	}
	id, err := q.UpsertStoreReleaseIfChanged(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		id, err = q.GetStoreReleaseID(ctx, workerstore.GetStoreReleaseIDParams{OrgID: org, AppID: app, Platform: r.Platform, Track: r.Track, Build: r.Build})
		return id, false, err
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("upsert store release: %w", err)
	}
	return id, true, nil
}

// supersedeAbsent marks rows Play no longer lists on a listed track as superseded.
func supersedeAbsent(ctx context.Context, q *workerstore.Queries, jobID int64, org, app uuid.UUID, got synced) error {
	live := []string{storerelease.StatusDraft, storerelease.StatusInProgress, storerelease.StatusHalted, storerelease.StatusCompleted}
	for _, track := range got.tracks {
		keep := []string{}
		for _, r := range got.releases {
			if r.Track == track {
				keep = append(keep, r.Build)
			}
		}
		ids, err := q.SupersedeStoreReleasesW(ctx, workerstore.SupersedeStoreReleasesWParams{Source: "sync", OrgID: org, AppID: app,
			Platform: "android", Track: track, KeepBuilds: keep, Statuses: live})
		if err != nil {
			return fmt.Errorf("supersede store releases: %w", err)
		}
		for _, id := range ids {
			if err := auditStore(ctx, q, jobID, org, "store_release.sync", "success", "store_release", id); err != nil {
				return err
			}
		}
	}
	return nil
}
