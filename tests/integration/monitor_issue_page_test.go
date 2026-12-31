//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestIssuePageData covers the data behind the Sentry-style issue page (U1,
// docs/plans/sentry-ui-parity.md): each event's grouping, latest, oldest and
// recommended events, the last 24 hours' counts, first-seen times per version,
// who has seen the issue, and a device refused when it sends a grouping.
func TestIssuePageData(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Issue page").GetId()
	app := newApp(t, srv, owner, org, slugFor("pg")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	send := func(steps int, extra map[string]any) {
		t.Helper()
		e := map[string]any{"handled": false, "mechanism": "dartFlutter",
			"exceptions": []any{map[string]any{"type": "CartError", "message": "no element 42", "language": "dart",
				"frames": []any{map[string]any{"function": "Cart.pay", "file": "package:shop/cart.dart", "line": 12, "inApp": true}}}}}
		var list []any
		for range steps {
			list = append(list, map[string]any{"time": 1798675190000, "type": "step", "body": "tapped pay"})
		}
		if list != nil {
			e["steps"] = list
		}
		for k, v := range extra {
			e[k] = v
		}
		c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), monitorRecord(t, "error", e)))
		if c != 202 {
			t.Fatalf("records = %d %v", c, a)
		}
		drain(t)
	}
	send(0, nil)
	send(5, nil)
	send(1, nil)
	before, _, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), monitorRecord(t, "error", map[string]any{
		"handled": true, "mechanism": "captured", "grouping": map[string]any{"used": "app"},
		"exceptions": []any{map[string]any{"type": "X", "language": "dart", "frames": []any{}}}})))
	if before != 202 {
		t.Fatalf("a forged grouping = %d", before)
	}

	list, err := mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(list.Msg.GetData().GetIssues()) != 1 {
		t.Fatalf("issues = %v, %v (the forged grouping must be refused, not opened as an issue)", list, err)
	}
	number := list.Msg.GetData().GetIssues()[0].GetNumber()
	events := func(order string) []*customerv1.IssueEvent {
		t.Helper()
		r, err := mon.ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: number, Order: order, PageSize: 10}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Msg.GetData().GetEvents()
	}
	latest, oldest, rec := events("latest"), events("oldest"), events("recommended")
	if len(latest) != 3 || len(oldest) != 3 || latest[0].GetId() != oldest[2].GetId() || len(latest[0].GetSteps()) != 1 {
		t.Fatalf("latest %d, oldest %d events", len(latest), len(oldest))
	}
	if len(rec) != 1 || len(rec[0].GetSteps()) != 5 {
		t.Fatalf("recommended = %v, want the event with five steps", rec)
	}
	g := latest[0].GetGrouping()
	if g.GetUsed() != "app" || len(g.GetHashes()) != 3 || g.GetHashes()[0].GetLines()[0] != "stack" || g.GetHashes()[2].GetLines()[2] != "no element <n>" {
		t.Fatalf("grouping = %v", g)
	}
	_, err = mon.ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: number, Order: "random"}))
	wantCode(t, "an unknown order", err, connect.CodeInvalidArgument)

	get := func(p person) *customerv1.GetIssueData {
		t.Helper()
		r, err := monitoringClient(srv, p).GetIssue(ctx, req(&customerv1.GetIssueRequest{OrganizationId: org, AppId: app, Number: number}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Msg.GetData()
	}
	get(viewer)
	d := get(owner)
	var sum int64
	for _, n := range d.GetIssue().GetHourly() {
		sum += n
	}
	if len(d.GetIssue().GetHourly()) != 24 || sum != 3 {
		t.Fatalf("hourly = %v", d.GetIssue().GetHourly())
	}
	if s := d.GetIssue().GetSeenBy(); len(s) != 2 || s[0].GetIdentityId() != owner.ID.String() || s[0].GetName() == "" {
		t.Fatalf("seen by = %v", s)
	}
	if v := d.GetVersions(); len(v) != 1 || v[0].GetFirstSeenTime() == nil {
		t.Fatalf("versions = %v", v)
	}
}
