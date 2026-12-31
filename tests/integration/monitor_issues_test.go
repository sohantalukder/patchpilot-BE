//go:build integration

package integration

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

func jsError(typ, message string, frames ...map[string]any) map[string]any {
	fs := make([]any, len(frames))
	for i, f := range frames {
		fs[i] = f
	}
	return map[string]any{"handled": false, "mechanism": "jsGlobal", "user": map[string]any{"id": "u-4821"},
		"exceptions": []any{map[string]any{"type": typ, "message": message, "language": "javascript", "frames": fs}}}
}

func jsFrame(fn, file string, line int) map[string]any {
	return map[string]any{"function": fn, "file": file, "line": line, "column": 3, "inApp": true}
}

// drain runs the worker's inbox job as pp_worker and fails unless the inbox empties.
func drain(t *testing.T) {
	t.Helper()
	if _, err := worker.DrainInbox(context.Background(), pool(t, workerURL), slog.New(slog.NewTextHandler(io.Discard, nil)), worker.NewLookups(testMonitorStore(t))); err != nil {
		t.Fatal(err)
	}
}

// TestMonitorIssues covers phase A2 on the server (ADR-0036 §14, §16, §18,
// §21, §24, §27): grouping into issues, counts, sampling, the overflow
// issue, new-issue alerts only for verified errors, issue states and
// regressions, who reads what, sensitive reads audited, and deletion by
// installation from the SDK (token required) and the console.
func TestMonitorIssues(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, dev, viewer, rm, billing, stranger := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "viewer"), newCustomer(t, "rm"),
		newCustomer(t, "billing"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Issues").GetId()
	app := newApp(t, srv, owner, org, slugFor("iss")).GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	join(t, srv, owner, org, rm, customerv1.Role_ROLE_RELEASE_MANAGER)
	join(t, srv, owner, org, billing, customerv1.Role_ROLE_BILLING)
	if _, err := emailAlertsClient(srv, owner).SetEmailAlerts(ctx, req(&customerv1.SetEmailAlertsRequest{OrganizationId: org, EventTypes: []string{"issue.created"}})); err != nil {
		t.Fatal(err)
	}
	mon := func(p person) interface {
		ListIssues(context.Context, *connect.Request[customerv1.ListIssuesRequest]) (*connect.Response[customerv1.ListIssuesResponse], error)
	} {
		return monitoringClient(srv, p)
	}
	if _, err := monitoringClient(srv, owner).SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	token, _ := ans["token"].(string)
	session := newV7(t)
	send := func(tok string, errs ...map[string]any) {
		t.Helper()
		var recs []map[string]any
		for _, e := range errs {
			recs = append(recs, monitorRecord(t, "error", e))
		}
		code, ans, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, session, recs...))
		if code != 202 || ans["accepted"] != float64(len(errs)) {
			t.Fatalf("records = %d %v", code, ans)
		}
	}

	// Grouping: one stack at two lines is one issue; another stack is a second;
	// a Hermes release error then a symbolicated one with the same message share an issue.
	cart := func(line int) map[string]any {
		return jsError("TypeError", "Cannot read property 'total' of undefined", jsFrame("CartPage.render", "src/cart.tsx", line), jsFrame("useTotal", "src/hooks.ts", 9))
	}
	hermes := jsError("TypeError", "undefined is not an object (evaluating 'a.price')", jsFrame("anonymous", "index.android.bundle", 1))
	send(token, cart(40), cart(47), jsError("RangeError", "Maximum call stack", jsFrame("walk", "src/tree.ts", 5)), hermes)
	send(token, jsError("TypeError", "undefined is not an object (evaluating 'b.price')", jsFrame("PriceTag.render", "src/price.tsx", 3)))
	drain(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_error_inbox"); n != 0 {
		t.Fatalf("%d errors left in the inbox", n)
	}
	list, err := mon(viewer).ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
	if err != nil {
		t.Fatal(err)
	}
	var cartI, rangeI, priceI *customerv1.Issue
	for _, i := range list.Msg.GetData().GetIssues() {
		switch {
		case i.GetCulprit() == "CartPage.render (src/cart.tsx)":
			cartI = i
		case i.GetType() == "RangeError":
			rangeI = i
		case i.GetMessage() == "undefined is not an object (evaluating 'a.price')":
			priceI = i
		}
	}
	if len(list.Msg.GetData().GetIssues()) != 3 || cartI == nil || rangeI == nil || priceI == nil || cartI.GetEvents() != 2 || cartI.GetInstallations() != 1 ||
		len(cartI.GetDaily()) != 14 || cartI.GetDaily()[13] != 2 {
		t.Fatalf("issues = %v", list.Msg.GetData().GetIssues())
	}
	if priceI.GetUnsymbolicated() || priceI.GetEvents() != 2 {
		t.Fatalf("the Hermes issue after its symbolicated twin = %v", priceI)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM webhook_events WHERE type = 'issue.created' AND org_id = $1", org); n != 3 {
		t.Fatalf("%d issue.created events for 3 verified new issues", n)
	}

	// An unverified error opens an issue but no alert.
	send("", jsError("SyntaxError", "forged", jsFrame("x", "src/x.ts", 1)))
	drain(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM webhook_events WHERE type = 'issue.created' AND org_id = $1", org); n != 3 {
		t.Fatalf("an unverified new issue emitted an alert (%d events)", n)
	}

	// Sampling: every error is counted, at most 20 an hour are kept in full.
	var many []map[string]any
	for range 25 {
		many = append(many, jsError("RangeError", "Maximum call stack", jsFrame("walk", "src/tree.ts", 5)))
	}
	send(token, many...)
	drain(t)
	rangeIssue := rangeI.GetNumber()
	if n := countInOrg(t, org, "SELECT events FROM app_issues WHERE app_id = $1 AND number = $2", app, rangeIssue); n != 26 {
		t.Fatalf("range issue counts %d events, want 26", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_error_events e JOIN app_issues i ON i.id = e.issue_id WHERE i.app_id = $1 AND i.number = $2", app, rangeIssue); n < 20 || n > 21 {
		t.Fatalf("range issue kept %d events, want 20 (21 across an hour boundary)", n)
	}

	// States: a viewer can't change one; a release manager resolves; a new error reopens it as regressed; ignored stays ignored.
	setState := func(p person, state string, numbers ...int32) (int32, error) {
		r, err := monitoringClient(srv, p).SetIssueState(ctx, req(&customerv1.SetIssueStateRequest{OrganizationId: org, AppId: app, Numbers: numbers, State: state}))
		if err != nil {
			return 0, err
		}
		return r.Msg.GetData().GetChanged(), nil
	}
	_, err = setState(viewer, "resolved", rangeIssue)
	wantCode(t, "a viewer resolving", err, connect.CodePermissionDenied)
	_, err = setState(rm, "closed", rangeIssue)
	wantCode(t, "an unknown state", err, connect.CodeInvalidArgument)
	if n, err := setState(rm, "resolved", rangeIssue); err != nil || n != 1 {
		t.Fatalf("resolve = %d, %v", n, err)
	}
	cartIssue := cartI.GetNumber()
	if n, err := setState(dev, "ignored", cartIssue); err != nil || n != 1 {
		t.Fatalf("ignore = %d, %v", n, err)
	}
	send(token, many[0], cart(50))
	drain(t)
	got, err := monitoringClient(srv, viewer).GetIssue(ctx, req(&customerv1.GetIssueRequest{OrganizationId: org, AppId: app, Number: rangeIssue}))
	if err != nil || got.Msg.GetData().GetIssue().GetState() != "unresolved" || got.Msg.GetData().GetIssue().GetRegressedTime() == nil || got.Msg.GetData().GetIssue().GetResolvedTime() != nil {
		t.Fatalf("regressed issue = %v, %v", got.Msg.GetData().GetIssue(), err)
	}
	if got, _ := monitoringClient(srv, viewer).GetIssue(ctx, req(&customerv1.GetIssueRequest{OrganizationId: org, AppId: app, Number: cartIssue})); got.Msg.GetData().GetIssue().GetState() != "ignored" {
		t.Fatalf("ignored issue = %v", got.Msg.GetData().GetIssue())
	}

	// Events: user ID hashes only for monitoring.sensitive, and each such read is audited.
	events := func(p person, user bool) (*customerv1.ListIssueEventsData, error) {
		r, err := monitoringClient(srv, p).ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: cartIssue, IncludeSensitive: user}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData(), nil
	}
	ev, err := events(viewer, false)
	if err != nil || len(ev.GetEvents()) != 1 || ev.GetEvents()[0].GetUserIdHash() != "" || ev.GetNextPageToken() == "" ||
		len(ev.GetEvents()[0].GetExceptions()[0].GetFrames()) != 2 {
		t.Fatalf("viewer events = %v, %v", ev, err)
	}
	_, err = events(viewer, true)
	wantCode(t, "a viewer revealing user IDs", err, connect.CodePermissionDenied)
	ev, err = events(dev, true)
	if err != nil || len(ev.GetEvents()[0].GetUserIdHash()) != 32 {
		t.Fatalf("developer events = %v, %v", ev, err)
	}
	if got := auditOutcomes(t, uuid.MustParse(org), "monitoring.sensitive_read"); got != "denied,success" && got != "success,denied" {
		t.Fatalf("sensitive read audit = %q", got)
	}
	short := ev.GetEvents()[0].GetInstallation()

	// Who reads: billing is refused, a stranger gets NotFound everywhere.
	_, err = mon(billing).ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
	wantCode(t, "billing listing issues", err, connect.CodePermissionDenied)
	_, err = mon(stranger).ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
	wantCode(t, "a stranger listing issues", err, connect.CodeNotFound)
	_, err = setState(stranger, "resolved", cartIssue)
	wantCode(t, "a stranger resolving", err, connect.CodeNotFound)
	_, err = monitoringClient(srv, stranger).GetInstallationRecords(ctx, req(&customerv1.GetInstallationRecordsRequest{OrganizationId: org, AppId: app, Installation: short}))
	wantCode(t, "a stranger reading an installation", err, connect.CodeNotFound)

	// Sessions and devices: find by short ID prefix, read the installation's records.
	found, err := monitoringClient(srv, viewer).FindInstallations(ctx, req(&customerv1.FindInstallationsRequest{OrganizationId: org, AppId: app, Query: short[:8]}))
	if err != nil || len(found.Msg.GetData().GetInstallations()) != 1 || found.Msg.GetData().GetInstallations()[0].GetId() != short {
		t.Fatalf("find = %v, %v", found, err)
	}
	_, err = monitoringClient(srv, viewer).FindInstallations(ctx, req(&customerv1.FindInstallationsRequest{OrganizationId: org, AppId: app, Query: ev.GetEvents()[0].GetUserIdHash()}))
	wantCode(t, "a viewer finding by user ID hash", err, connect.CodePermissionDenied)
	recs, err := monitoringClient(srv, viewer).GetInstallationRecords(ctx, req(&customerv1.GetInstallationRecordsRequest{OrganizationId: org, AppId: app, Installation: short}))
	if err != nil || len(recs.Msg.GetData().GetEntries()) == 0 || recs.Msg.GetData().GetEntries()[0].GetKind() != "error" || recs.Msg.GetData().GetEntries()[0].GetIssueNumber() == 0 {
		t.Fatalf("installation records = %v, %v", recs, err)
	}

	// Deletion from the SDK needs the installation's token; the worker then deletes its records and the counts stay.
	code, _, _ := postMonitor(t, in, "/v1/monitor/delete", monitorConfig(org, app, installation, "4.2.0", ""))
	if code != 401 {
		t.Fatalf("delete without a token = %d, want 401", code)
	}
	if code, _, _ = postMonitor(t, in, "/v1/monitor/delete", monitorConfig(org, app, "someone-else-1", "4.2.0", token)); code != 401 {
		t.Fatalf("delete with another installation's token = %d, want 401", code)
	}
	if code, _, _ = postMonitor(t, in, "/v1/monitor/delete", monitorConfig(org, app, installation, "4.2.0", token)); code != 202 {
		t.Fatalf("delete = %d, want 202", code)
	}
	before := countInOrg(t, org, "SELECT sum(events)::int FROM app_issues WHERE app_id = $1", app)
	if _, err := worker.DeleteInstallations(ctx, pool(t, workerURL)); err != nil {
		t.Fatal(err)
	}
	if n := countInOrg(t, org, "SELECT (SELECT count(*) FROM app_error_events WHERE app_id = $1) + (SELECT count(*) FROM monitor_deletions)", app); n != 0 {
		t.Fatalf("%d rows left after deleting the only installation", n)
	}
	if after := countInOrg(t, org, "SELECT sum(events)::int FROM app_issues WHERE app_id = $1", app); after != before {
		t.Fatalf("issue counts moved from %d to %d", before, after)
	}

	// From the console: owners and admins only.
	send(token, cart(60))
	drain(t)
	del := func(p person) error {
		_, err := monitoringClient(srv, p).DeleteInstallationRecords(ctx, req(&customerv1.DeleteInstallationRecordsRequest{OrganizationId: org, AppId: app, Installation: short}))
		return err
	}
	wantCode(t, "a developer deleting an installation", del(dev), connect.CodePermissionDenied)
	if err := del(owner); err != nil {
		t.Fatal(err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM monitor_deletions WHERE source = 'console'"); n != 1 {
		t.Fatalf("%d console deletion requests", n)
	}
	if got := auditOutcomes(t, uuid.MustParse(org), "monitoring.installation_deleted"); got != "denied,success" && got != "success,denied" {
		t.Fatalf("deletion audit = %q", got)
	}
}

// TestMonitorIssueOverflow: past 100 new issues in an hour, further new
// errors join the app's one overflow issue and leave no hashes behind.
func TestMonitorIssueOverflow(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Flood").GetId()
	app := newApp(t, srv, owner, org, slugFor("flood")).GetId()
	turnMonitoringOn(t, org, app)
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	token, _ := ans["token"].(string)
	session := newV7(t)
	for b := range 2 {
		var recs []map[string]any
		for i := range 51 {
			recs = append(recs, monitorRecord(t, "error", jsError(fmt.Sprintf("Unique%dError", b*51+i), "boom", jsFrame(fmt.Sprintf("f%d", b*51+i), "src/a.ts", 1))))
		}
		if code, ans, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, token, session, recs...)); code != 202 || ans["accepted"] != float64(51) {
			t.Fatalf("records = %d %v", code, ans)
		}
	}
	drain(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_issues WHERE app_id = $1 AND NOT overflow", app); n != 100 {
		t.Fatalf("%d ordinary issues, want 100", n)
	}
	if n := countInOrg(t, org, "SELECT events FROM app_issues WHERE app_id = $1 AND overflow", app); n != 2 {
		t.Fatalf("overflow issue holds %d events, want 2", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_issue_hashes h JOIN app_issues i ON i.id = h.issue_id WHERE i.overflow"); n != 0 {
		t.Fatalf("overflow issue has %d hashes", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM webhook_events WHERE type = 'issue.created' AND org_id = $1", org); n != 0 {
		t.Fatalf("%d alerts with nobody subscribed", n)
	}
	_ = ctx
}
