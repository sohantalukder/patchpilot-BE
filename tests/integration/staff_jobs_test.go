//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
)

func jobsClient(srv *httptest.Server, p person) adminv1connect.JobsClient {
	return adminv1connect.NewJobsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
}

// TestStaffRetryOnlySafeFailedJobs checks P9.4: operations, security and
// staff admins list failed jobs without their arguments; only operations
// retry, only failed jobs of allowlisted kinds, and retries are audited.
func TestStaffRetryOnlySafeFailedJobs(t *testing.T) {
	ctx := context.Background()
	staff := staffServer(t, "mfa")
	insert := func(kind string) int64 {
		var id int64
		err := pool(t, ownerURL).QueryRow(ctx, `INSERT INTO river.river_job (kind, args, state, attempt, max_attempts, finalized_at, errors, queue)
			VALUES ($1, '{"org_id":"secret-arg"}', 'discarded', 1, 1, now(), ARRAY['{"at":"2026-12-25T10:00:00Z","attempt":1,"error":"rollup timed out"}'::jsonb], 'default')
			RETURNING id`, kind).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	rollup, check, odd := insert("telemetry_rollup"), insert("ticket_attachment_check"), insert("not_on_the_list")

	ops, sec, sam := newStaff(t, "ops-olu"), newStaff(t, "sec-sia"), newStaff(t, "support-sam")
	for p, role := range map[*person]string{&ops: "operations", &sec: "security", &sam: "support"} {
		if _, err := pool(t, ownerURL).Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	_, err := jobsClient(staff, sam).ListFailedJobs(ctx, req(&adminv1.ListFailedJobsRequest{}))
	wantCode(t, "support listing jobs", err, connect.CodePermissionDenied)
	list, err := jobsClient(staff, sec).ListFailedJobs(ctx, req(&adminv1.ListFailedJobsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, j := range list.Msg.GetData().GetJobs() {
		seen = seen || (j.GetId() == rollup && j.GetLastError() == "rollup timed out" && j.GetState() == "discarded")
	}
	if !seen || strings.Contains(list.Msg.String(), "secret-arg") {
		t.Fatalf("security's list = %v; want the rollup with its error and no arguments", list.Msg)
	}

	retry := func(p person, id int64) error {
		_, err := jobsClient(staff, p).RetryJob(ctx, req(&adminv1.RetryJobRequest{Id: id}))
		return err
	}
	wantCode(t, "security retrying", retry(sec, rollup), connect.CodePermissionDenied)
	wantCode(t, "a kind not on the list", retry(ops, odd), connect.CodeNotFound)
	if err := retry(ops, rollup); err != nil {
		t.Fatalf("operations retrying: %v", err)
	}
	var state string
	if err := pool(t, ownerURL).QueryRow(ctx, "SELECT state::text FROM river.river_job WHERE id = $1", rollup).Scan(&state); err != nil || state != "available" {
		t.Fatalf("retried job state = %q %v, want available", state, err)
	}
	if err := retry(ops, check); err != nil {
		t.Fatalf("operations retrying a ticket attachment check (migration 00020): %v", err)
	}
	wantCode(t, "retrying a job that isn't failed", retry(ops, rollup), connect.CodeNotFound)
	var audited int
	if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM staff.audit_events WHERE action = $1 AND actor_id = $2", "jobs.retry:"+strconv.FormatInt(rollup, 10), ops.ID).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("retry audit = %d %v, want 1", audited, err)
	}
	if _, err := pool(t, adminURL).Exec(ctx, "UPDATE river.river_job SET state = 'available' WHERE id = $1", odd); sqlState(err) != insufficientPrivilege {
		t.Fatalf("admin role updating jobs directly: %v, want permission denied", err)
	}
	if _, err := pool(t, ownerURL).Exec(ctx, "DELETE FROM river.river_job WHERE id = ANY($1)", []int64{rollup, check, odd}); err != nil {
		t.Fatal(err)
	}
}
