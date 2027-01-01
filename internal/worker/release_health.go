package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// ReleaseHealthArgs recomputes the release health counters of dirty days (ADR-0049).
type ReleaseHealthArgs struct{}

// Kind names the job.
func (ReleaseHealthArgs) Kind() string { return "release_health" }

type releaseHealthWorker struct {
	river.WorkerDefaults[ReleaseHealthArgs]
	pool *pgxpool.Pool
	log  *slog.Logger
}

func (w *releaseHealthWorker) Work(ctx context.Context, _ *river.Job[ReleaseHealthArgs]) error {
	_, err := RollupReleaseHealth(ctx, w.pool)
	return err
}

// sessionDays is how long session rows last; older days' counters are final.
const sessionDays = 8

// RollupReleaseHealth claims up to 200 dirty days per organization (100
// organizations a run), recomputes each from its session rows, drops counters
// past 90 days and returns how many days it recomputed. pool connects as
// pp_worker; the periodic job and tests call it.
func RollupReleaseHealth(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	orgs, err := workerstore.New(pool).ReleaseDirtyOrgs(ctx, 100)
	if err != nil {
		return 0, fmt.Errorf("release dirty orgs: %w", err)
	}
	bounds := monitor.DurationBounds
	oldest := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-sessionDays)
	n := 0
	for _, org := range orgs {
		err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
			days, err := q.ClaimReleaseDays(ctx, workerstore.ClaimReleaseDaysParams{OrgID: org, MaxRows: 200})
			if err != nil {
				return err
			}
			for _, d := range days {
				if d.Day.Time.Before(oldest) {
					continue
				}
				day := pgtype.Date{Time: d.Day.Time, Valid: true}
				if err := q.DeleteReleaseDay(ctx, workerstore.DeleteReleaseDayParams{OrgID: org, AppID: d.AppID, Day: day}); err != nil {
					return err
				}
				if err := q.DeleteReleaseDayInstallations(ctx, workerstore.DeleteReleaseDayInstallationsParams{OrgID: org, AppID: d.AppID, Day: day}); err != nil {
					return err
				}
				if err := q.InsertReleaseDay(ctx, workerstore.InsertReleaseDayParams{OrgID: org, AppID: d.AppID, Day: day, Bounds: bounds}); err != nil {
					return fmt.Errorf("release day: %w", err)
				}
				if err := q.InsertReleaseDayInstallations(ctx, workerstore.InsertReleaseDayInstallationsParams{OrgID: org, AppID: d.AppID, Day: day}); err != nil {
					return fmt.Errorf("release installations: %w", err)
				}
				n++
			}
			if _, err := q.DeleteOldReleaseDays(ctx, org); err != nil {
				return err
			}
			_, err = q.DeleteOldReleaseInstallations(ctx, org)
			return err
		})
		if err != nil {
			return n, fmt.Errorf("org %s: %w", org, err)
		}
	}
	return n, nil
}
