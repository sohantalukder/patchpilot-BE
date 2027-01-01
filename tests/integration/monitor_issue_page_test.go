//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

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

// TestEventContexts sends the U2 members (ADR-0042) and reads them back on the
// issue page: context groups with only their known members, device members in
// full, step levels and kinds, and the SDK's integrations from the batch.
func TestEventContexts(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Contexts").GetId()
	app := newApp(t, srv, owner, org, slugFor("cx")).GetId()
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	now := time.Now().UnixMilli()
	b := monitorBatch(t, org, app, installation, ans["token"].(string), newV7(t), monitorRecord(t, "error", map[string]any{
		"handled": true, "mechanism": "captured",
		"exceptions": []any{map[string]any{"type": "CartError", "language": "dart", "frames": []any{map[string]any{"function": "Cart.pay", "inApp": true}}}},
		"contexts": map[string]any{
			"culture":       map[string]any{"locale": "en_BD", "timezone": "Asia/Dhaka", "is24Hour": true, "email": "a@example.com"},
			"accessibility": map[string]any{"fontScale": 1.3, "screenReader": false},
			"runtime":       map[string]any{"name": "flutter", "version": "3.44.2", "mode": "release"},
			"secrets":       map[string]any{"token": "x"},
		},
		"steps": []any{
			map[string]any{"time": now - 3000, "type": "screen", "name": "/checkout", "from": "/cart"},
			map[string]any{"time": now - 2000, "type": "device", "event": "batteryLow", "level": "warning"},
			map[string]any{"time": now - 1000, "type": "orientation", "orientation": "landscape"},
		},
	}))
	b["sdk"].(map[string]any)["integrations"] = []any{"flutterError", "screenshots", "not valid!"}
	b["device"].(map[string]any)["memoryTotalBytes"] = 4_000_000_000
	b["device"].(map[string]any)["thermalState"] = "serious"
	if c, a, _ := postMonitor(t, in, "/v1/monitor/records", b); c != 202 {
		t.Fatalf("records = %d %v", c, a)
	}
	drain(t)
	list, err := mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(list.Msg.GetData().GetIssues()) != 1 {
		t.Fatalf("issues = %v, %v", list, err)
	}
	r, err := mon.ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: list.Msg.GetData().GetIssues()[0].GetNumber(), PageSize: 1}))
	if err != nil || len(r.Msg.GetData().GetEvents()) != 1 {
		t.Fatalf("events = %v, %v", r, err)
	}
	e := r.Msg.GetData().GetEvents()[0]
	c := e.GetContexts()
	if len(c) != 3 || c["culture"].GetValues()["locale"] != "en_BD" || c["culture"].GetValues()["is24Hour"] != "true" ||
		c["culture"].GetValues()["email"] != "" || c["accessibility"].GetValues()["fontScale"] != "1.3" || c["runtime"].GetValues()["mode"] != "release" {
		t.Fatalf("contexts = %v", c)
	}
	if e.GetDevice()["memoryTotalBytes"] != "4000000000" || e.GetDevice()["thermalState"] != "serious" {
		t.Fatalf("device = %v", e.GetDevice())
	}
	s := e.GetSteps()
	if len(s) != 3 || s[0].GetText() != "/cart → /checkout" || s[1].GetType() != "device" || s[1].GetLevel() != "warning" || s[2].GetText() != "landscape" {
		t.Fatalf("steps = %v", s)
	}
	if got := e.GetSdkIntegrations(); len(got) != 2 || got[1] != "screenshots" {
		t.Fatalf("integrations = %v", got)
	}
}
