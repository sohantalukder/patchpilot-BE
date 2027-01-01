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

// TestLogs covers the Logs screen and the issue page's Logs section (U4,
// ADR-0044): the Logs query over columns and attributes, paging, the logs of
// an error's session around it, and who may read them.
func TestLogs(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Logs").GetId()
	app := newApp(t, srv, owner, org, slugFor("lg")).GetId()
	newOrgFor(t, orgClient(srv, stranger), "Elsewhere")
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	at := func(ago time.Duration) int64 { return time.Now().Add(-ago).UnixMilli() }
	logRec := func(ago time.Duration, severity, body string, attrs map[string]any) map[string]any {
		r := monitorRecord(t, "log", map[string]any{"severity": severity, "body": body, "logger": "net", "attributes": attrs})
		r["time"] = at(ago)
		return r
	}
	errRec := monitorRecord(t, "error", map[string]any{"handled": false, "mechanism": "dartFlutter",
		"exceptions": []any{map[string]any{"type": "CartError", "message": "no element", "language": "dart",
			"frames": []any{map[string]any{"function": "Cart.pay", "inApp": true}}}}})
	errRec["time"] = at(2 * time.Minute)
	session := newV7(t)
	c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, session,
		logRec(20*time.Minute, "info", "app started", nil),
		logRec(5*time.Minute, "warning", "cache miss for cart 42", map[string]any{"tier": "gold", "retry": 2}),
		logRec(3*time.Minute, "error", "request timed out", map[string]any{"tier": "free"}),
		errRec))
	if c != 202 {
		t.Fatalf("records = %d %v", c, a)
	}
	c, a, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), logRec(time.Minute, "debug", "other session", nil)))
	if c != 202 {
		t.Fatalf("records = %d %v", c, a)
	}
	drain(t)

	list := func(p person, query string, size int32, token string) *customerv1.ListLogsData {
		t.Helper()
		r, err := monitoringClient(srv, p).ListLogs(ctx, req(&customerv1.ListLogsRequest{OrganizationId: org, AppId: app, Query: query, PageSize: size, PageToken: token}))
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		return r.Msg.GetData()
	}
	bodies := func(d *customerv1.ListLogsData) []string {
		var out []string
		for _, l := range d.GetLogs() {
			out = append(out, l.GetBody())
		}
		return out
	}
	all := list(viewer, "", 0, "")
	if got := bodies(all); len(got) != 4 || got[0] != "other session" || got[3] != "app started" {
		t.Fatalf("all logs = %v", got)
	}
	first := all.GetLogs()[1]
	if first.GetSeverity() != "error" || first.GetLogger() != "net" || first.GetAttributes()["tier"] != "free" || len(first.GetInstallation()) != 16 ||
		first.GetSessionId() != session || first.GetAppVersion() != "4.2.0" || first.GetDevice()["model"] != "Pixel 8" || first.GetChannel() != "production" {
		t.Fatalf("a log = %v", first)
	}
	if got := list(viewer, "", 0, "").GetLogs()[2].GetAttributes()["retry"]; got != "2" {
		t.Fatalf("a number attribute = %q", got)
	}
	for query, want := range map[string]int{
		"severity:error":                1,
		"!severity:debug level:warning": 1,
		"tier:gold":                     1,
		"!tier:gold":                    3,
		"timed":                         1,
		`"cart 42" logger:net`:          1,
		"session:" + session:            3,
		"installation:" + first.GetInstallation():                                  4,
		`device:"Pixel 8" release:4.2.0 channel:production platform:android os:15`: 4,
		"release:9": 0,
	} {
		if got := bodies(list(owner, query, 0, "")); len(got) != want {
			t.Errorf("%q = %v, want %d", query, got, want)
		}
	}
	page := list(owner, "", 3, "")
	if len(page.GetLogs()) != 3 || page.GetNextPageToken() == "" {
		t.Fatalf("page 1 = %v", page)
	}
	if rest := bodies(list(owner, "", 3, page.GetNextPageToken())); len(rest) != 1 || rest[0] != "app started" {
		t.Fatalf("page 2 = %v", rest)
	}
	for _, bad := range []string{"severity:fatal", "session:abc", `"open`} {
		_, err := mon.ListLogs(ctx, req(&customerv1.ListLogsRequest{OrganizationId: org, AppId: app, Query: bad}))
		wantCode(t, "query "+bad, err, connect.CodeInvalidArgument)
	}
	_, err := mon.ListLogs(ctx, req(&customerv1.ListLogsRequest{OrganizationId: org, AppId: app, Days: 91}))
	wantCode(t, "91 days", err, connect.CodeInvalidArgument)
	_, err = monitoringClient(srv, stranger).ListLogs(ctx, req(&customerv1.ListLogsRequest{OrganizationId: org, AppId: app}))
	wantCode(t, "another organization's logs", err, connect.CodeNotFound)

	// The issue page: the error's session from 15 minutes before it, so "app started" (18 minutes before) is left out.
	issues, err := mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(issues.Msg.GetData().GetIssues()) != 1 {
		t.Fatalf("issues = %v, %v", issues, err)
	}
	number := issues.Msg.GetData().GetIssues()[0].GetNumber()
	events, err := mon.ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: number}))
	if err != nil || len(events.Msg.GetData().GetEvents()) != 1 {
		t.Fatalf("events = %v, %v", events, err)
	}
	eventID := events.Msg.GetData().GetEvents()[0].GetId()
	r, err := monitoringClient(srv, viewer).ListEventLogs(ctx, req(&customerv1.ListEventLogsRequest{OrganizationId: org, AppId: app, Number: number, EventId: eventID}))
	if err != nil {
		t.Fatal(err)
	}
	var near []string
	for _, l := range r.Msg.GetData().GetLogs() {
		near = append(near, l.GetBody())
	}
	if len(near) != 2 || near[0] != "request timed out" || near[1] != "cache miss for cart 42" {
		t.Fatalf("event logs = %v", near)
	}
	r, err = mon.ListEventLogs(ctx, req(&customerv1.ListEventLogsRequest{OrganizationId: org, AppId: app, Number: number + 1, EventId: eventID}))
	if err != nil || len(r.Msg.GetData().GetLogs()) != 0 {
		t.Fatalf("another issue's number = %v, %v", r, err)
	}
	_, err = mon.ListEventLogs(ctx, req(&customerv1.ListEventLogsRequest{OrganizationId: org, AppId: app, Number: number, EventId: "nope"}))
	wantCode(t, "a bad event ID", err, connect.CodeNotFound)
	_, err = monitoringClient(srv, stranger).ListEventLogs(ctx, req(&customerv1.ListEventLogsRequest{OrganizationId: org, AppId: app, Number: number, EventId: eventID}))
	wantCode(t, "another organization's event logs", err, connect.CodeNotFound)
}
