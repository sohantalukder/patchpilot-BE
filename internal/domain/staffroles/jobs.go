package staffroles

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

var (
	// jobReaders see failed worker jobs; only operations retries them (P9.4).
	jobReaders  = []Role{Operations, Security, StaffAdmin}
	jobRetriers = []Role{Operations}
)

// FailedJob is a worker job that failed, is waiting to retry, or was cancelled. Never its arguments.
type FailedJob struct {
	ID                    int64
	Kind, State           string
	Attempt, MaxAttempts  int
	LastError             string
	CreatedAt, FinishedAt time.Time
}

// FailedJobs lists one page of failed, retrying or cancelled jobs, newest
// first, and the token for the next page ("" at the end).
func (s *Service) FailedJobs(ctx context.Context, actor uuid.UUID, p paging.Request) ([]FailedJob, string, error) {
	bid, err := paging.IntArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	if err := s.requireAny(ctx, actor, jobReaders, "jobs.list", uuid.Nil); err != nil {
		return nil, "", err
	}
	rows, err := staffstore.New(s.pool).StaffListFailedJobs(ctx, staffstore.StaffListFailedJobsParams{BeforeID: bid, Search: search, MaxRows: limit + 1})
	if err != nil {
		return nil, "", fmt.Errorf("failed jobs: %w", err)
	}
	rows, next := paging.Trim(rows, limit, func(r staffstore.StaffListFailedJobsRow) string { return paging.IntToken(r.ID) })
	out := make([]FailedJob, 0, len(rows))
	for _, r := range rows {
		out = append(out, FailedJob{ID: r.ID, Kind: r.Kind, State: r.State, Attempt: int(r.Attempt), MaxAttempts: int(r.MaxAttempts),
			LastError: truncateError(r.LastError), CreatedAt: r.CreatedAt.Time, FinishedAt: r.FinalizedAt.Time})
	}
	return out, next, nil
}

// RetryJob schedules a failed job of an allowlisted, idempotent kind to run
// again now (operations only, audited). Anything else is NotFound.
func (s *Service) RetryJob(ctx context.Context, actor uuid.UUID, id int64) error {
	if err := s.requireAny(ctx, actor, jobRetriers, "jobs.retry", uuid.Nil); err != nil {
		return err
	}
	q := staffstore.New(s.pool)
	ok, err := q.StaffRetryJob(ctx, id)
	if err != nil {
		return fmt.Errorf("retry job: %w", err)
	}
	if !ok {
		return ErrNotFound
	}
	// The audit target is a uuid; job IDs are numbers, so the job is named in the action.
	return auditOn(ctx, q, actor, "jobs.retry:"+strconv.FormatInt(id, 10), "success", "", uuid.Nil)
}

// truncateError keeps a job error short for the staff page.
func truncateError(e string) string {
	if r := []rune(e); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return e
}
