//go:build integration

package integration

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
)

// scoped narrows a staff list, which spans every organization and earlier
// tests, to this test's rows: an empty search becomes the test's tag.
func scoped(tag string, list pageFn) pageFn {
	return func(size int32, token, search string) ([]string, string, error) {
		if search == "" {
			search = tag
		}
		return list(size, token, search)
	}
}

// The staff lists page without gaps or repeats and search what the admin
// dashboard shows: the audit log, crash groups and crashes, billing events,
// holds (open first), failed jobs, staff, the caller's grants and tickets.
func TestStaffListsPageAndSearch(t *testing.T) {
	ctx := context.Background()
	srv, staff := customerServer(t), staffServer(t, "mfa")
	startWorker(t)
	tag := fmt.Sprintf("pg%08x", rand.Uint32())
	owners := pool(t, ownerURL)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := owners.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	me := newStaff(t, tag+"-me")
	for _, role := range []string{"staff_admin", "security", "operations", "billing", "support"} {
		exec("INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", me.ID, role)
	}
	interceptor := connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+me.Token))

	exec(`INSERT INTO staff.audit_events (actor_id, action, outcome, target_type, request_id, occurred_at)
		SELECT $1, 'pages.' || $2 || CASE WHEN g = 1 THEN '_hold' ELSE '_look' END, 'success', 'organization', 'r-' || g, now() - interval '1 minute'
		FROM generate_series(1, 3) g`, me.ID, tag)
	ac := auditClient(staff, me)
	checkPages(t, "staff audit", scoped(tag, func(size int32, token, search string) ([]string, string, error) {
		res, err := ac.ListStaffAudit(ctx, req(&adminv1.ListStaffAuditRequest{PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetEvents(), (*adminv1.StaffAuditEvent).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}), 3, map[string]int{"pages " + tag + " hold": 1, "pages " + tag + " look": 2})

	fp := fmt.Sprintf("%016x", rand.Uint64())
	exec(`INSERT INTO ops.crashes (occurred_at, source, service, message, fingerprint, url, release)
		SELECT now() - g * interval '1 minute', 'server', 'customer-api', $1 || ' boom ' || g, $2,
		       'https://console.example.test/p' || g, 'rel-' || g
		FROM generate_series(1, 3) g`, tag, fp)
	exec(`INSERT INTO ops.crashes (occurred_at, source, service, message, fingerprint)
		SELECT now() - interval '1 hour', 'worker', 'worker', $1 || ' other ' || g, substr(md5($1 || g), 1, 16) FROM generate_series(1, 2) g`, tag)
	dc := adminv1connect.NewDebugClient(staff.Client(), staff.URL, connect.WithProtoJSON(), interceptor)
	checkPages(t, "crash groups", scoped(tag, func(size int32, token, search string) ([]string, string, error) {
		res, err := dc.ListCrashGroups(ctx, req(&adminv1.ListCrashGroupsRequest{Days: 7, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetGroups(), (*adminv1.CrashGroup).GetFingerprint), res.Msg.GetData().GetNextPageToken(), nil
	}), 3, map[string]int{tag + " other": 2, tag + " boom 1": 1})
	checkPages(t, "crashes", func(size int32, token, search string) ([]string, string, error) {
		res, err := dc.ListCrashes(ctx, req(&adminv1.ListCrashesRequest{Fingerprint: fp, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetCrashes(), func(c *adminv1.Crash) string { return strconv.FormatInt(c.GetId(), 10) }), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"/p2": 1, "REL-": 3})

	// Only the API may write billing events; they arrive at one instant, so paging breaks ties on the event ID.
	if _, err := pool(t, customerURL).Exec(ctx, `INSERT INTO billing_events (event_id, event_type, occurred_at, payload)
		SELECT 'evt_' || $1 || lpad(g::text, 16, '0'), CASE WHEN g = 1 THEN 'transaction.completed' ELSE 'subscription.updated' END, now(), '{}'
		FROM generate_series(1, 3) g`, tag); err != nil {
		t.Fatal(err)
	}
	fc := financeClient(staff, me)
	checkPages(t, "billing events", scoped(tag, func(size int32, token, search string) ([]string, string, error) {
		res, err := fc.ListBillingEvents(ctx, req(&adminv1.ListBillingEventsRequest{PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetEvents(), (*adminv1.BillingEvent).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}), 3, map[string]int{tag + "0000000000000002": 1})

	exec(`INSERT INTO river.river_job (kind, args, state, attempt, max_attempts, finalized_at, errors, queue)
		SELECT $1 || '_' || g, '{}', 'discarded', 1, 1, now(), ARRAY[jsonb_build_object('at', now(), 'attempt', 1, 'error', 'timed out ' || g)], 'default'
		FROM generate_series(1, 3) g`, tag)
	jc := jobsClient(staff, me)
	checkPages(t, "failed jobs", scoped(tag, func(size int32, token, search string) ([]string, string, error) {
		res, err := jc.ListFailedJobs(ctx, req(&adminv1.ListFailedJobsRequest{PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetJobs(), func(j *adminv1.FailedJob) string { return strconv.FormatInt(j.GetId(), 10) }), res.Msg.GetData().GetNextPageToken(), nil
	}), 3, map[string]int{tag + "_2": 1})

	newStaff(t, tag+"-ann")
	newStaff(t, tag+"-bob")
	rc := staffRolesClient(staff, me)
	checkPages(t, "staff", scoped(tag, func(size int32, token, search string) ([]string, string, error) {
		res, err := rc.ListStaff(ctx, req(&adminv1.ListStaffRequest{PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetStaff(), (*adminv1.StaffMember).GetIdentityId), res.Msg.GetData().GetNextPageToken(), nil
	}), 3, map[string]int{tag + "-ann": 1})

	owner := newCustomer(t, "Hal Holder")
	org := newOrgFor(t, orgClient(srv, owner), "Held "+tag).GetId()
	orgID := uuid.MustParse(org)
	requestAccess(t, staff, me, org, "Look at the failing rollout")
	requestAccess(t, staff, me, newOrgFor(t, orgClient(srv, owner), "Other "+tag).GetId(), "Check billing setup")
	requestAccess(t, staff, me, newOrgFor(t, orgClient(srv, owner), "Third "+tag).GetId(), "Check the webhooks")
	gc := staffSupportClient(staff, me)
	checkPages(t, "my grants", func(size int32, token, search string) ([]string, string, error) {
		res, err := gc.ListMyGrants(ctx, req(&adminv1.ListMyGrantsRequest{PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetGrants(), (*adminv1.SupportGrant).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"rollout": 1, "requested": 3})

	if err := execInTenant(owners, orgID, `INSERT INTO tickets (org_id, number, org_name, subject, created_by, created_by_name, updated_at)
		SELECT $1, g, 'Held ' || $3, CASE WHEN g = 1 THEN 'Crash after update' ELSE 'Question ' || g END, $2, 'Hal Holder', now() - g * interval '1 minute'
		FROM generate_series(1, 3) g`, orgID, owner.ID, tag); err != nil {
		t.Fatal(err)
	}
	kc := staffTicketsClient(staff, me)
	checkPages(t, "staff tickets", scoped(tag, func(size int32, token, search string) ([]string, string, error) {
		res, err := kc.ListTickets(ctx, req(&adminv1.ListTicketsRequest{PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetTickets(), (*adminv1.TicketSummary).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}), 3, map[string]int{"held " + tag: 3, tag + "%": 0})
	if res, err := kc.ListTickets(ctx, req(&adminv1.ListTicketsRequest{Search: "hal holder", PageSize: 200})); err != nil || len(res.Msg.GetData().GetTickets()) < 3 {
		t.Fatalf("staff tickets by who opened them: %v", err)
	}

	ic := incidentsClient(staff, me)
	var holds []string
	for i := range 3 {
		// A hold pauses its deployment until the customer resumes, so each hold needs its own deployment.
		s := shipApp(t, srv, owner, org, newTrust(t), 1)
		dep := createDeployment(t, srv, s, s.update, "staging", 10000)["id"].(string)
		if st := rollout(t, srv, s, dep, 10000); st["status"] != "published" {
			t.Fatalf("rollout = %v", st)
		}
		res, err := ic.HoldDeployment(ctx, req(&adminv1.HoldDeploymentRequest{OrganizationId: org, DeploymentId: dep, Reason: tag + " crash spike " + strconv.Itoa(i)}))
		if err != nil {
			t.Fatal(err)
		}
		holds = append(holds, res.Msg.GetData().GetHoldId())
		if i < 2 {
			if _, err := ic.ReleaseHold(ctx, req(&adminv1.ReleaseHoldRequest{HoldId: holds[i], Note: "fixed"})); err != nil {
				t.Fatal(err)
			}
		}
	}
	listHolds := scoped(tag, func(size int32, token, search string) ([]string, string, error) {
		res, err := ic.ListHolds(ctx, req(&adminv1.ListHoldsRequest{PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetHolds(), (*adminv1.DeploymentHold).GetId), res.Msg.GetData().GetNextPageToken(), nil
	})
	checkPages(t, "holds", listHolds, 3, map[string]int{tag + " crash spike 1": 1})
	if order, _, _ := listHolds(200, "", ""); strings.Join(order, ",") != strings.Join([]string{holds[2], holds[1], holds[0]}, ",") {
		t.Errorf("holds = %v, want the open one, then the released ones newest first (%v)", order, holds)
	}
}
