//go:build integration

package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// evaluate runs the worker's monitor job now, as pp_worker.
func evaluate(t *testing.T) int {
	t.Helper()
	n, err := worker.EvaluateMonitors(context.Background(), pool(t, workerURL), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func ptr[T any](v T) *T { return &v }

// toReceiver sends every request to the receiver, whatever its host, as Slack's would go to hooks.slack.com.
type toReceiver struct {
	rt   http.RoundTripper
	host string
}

func (x toReceiver) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Host, r.Host = x.host, x.host
	return x.rt.RoundTrip(r)
}

// TestMonitors covers U8 (ADR-0048): who may edit monitors, the checks on a
// rule and its targets, the version check, issue monitors firing once per
// issue within their quiet period, number monitors changing level, the
// release guardrail pausing a rollout, Slack channels sealed and posted to,
// the history, tenancy and the audit trail.
func TestMonitors(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, dev, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Monitors").GetId()
	// The worker verifies the shipped artifacts, then stops, so the test alone runs the monitor job.
	w := startWorker(t)
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	if err := w.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	app := s.app
	strangerOrg := newOrgFor(t, orgClient(srv, stranger), "Elsewhere").GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	if _, err := monitoringClient(srv, owner).SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	targets, err := monitoringClient(srv, viewer).GetMonitorTargets(ctx, req(&customerv1.GetMonitorTargetsRequest{OrganizationId: org}))
	if err != nil || len(targets.Msg.GetData().GetMembers()) != 3 {
		t.Fatalf("targets = %v, %v", targets, err)
	}
	var ownerID string
	for _, m := range targets.Msg.GetData().GetMembers() {
		if strings.Contains(m.GetName(), "owner") {
			ownerID = m.GetId()
		}
	}
	create := func(p person, orgID string, f *customerv1.MonitorFields) (*customerv1.Monitor, error) {
		res, err := monitoringClient(srv, p).CreateMonitor(ctx, req(&customerv1.CreateMonitorRequest{OrganizationId: orgID, AppId: app, Fields: f}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData().GetMonitor(), nil
	}
	issueRule := func() *customerv1.MonitorFields {
		return &customerv1.MonitorFields{Name: "New and frequent", Kind: "issue", EmailTo: []string{ownerID},
			Issue: &customerv1.IssueMonitorRule{Triggers: []string{"new", "frequency"}, EventCount: 2, EventHours: 1}}
	}

	// Who may create, and what is refused.
	issueMon, err := create(dev, org, issueRule())
	if err != nil || issueMon.GetVersion() != 1 || issueMon.GetFields().GetQuietMinutes() != 30 || issueMon.GetLevel() != "ok" {
		t.Fatalf("issue monitor = %v, %v", issueMon, err)
	}
	_, err = create(viewer, org, issueRule())
	wantCode(t, "a viewer creating a monitor", err, connect.CodePermissionDenied)
	_, err = create(stranger, org, issueRule())
	wantCode(t, "another organization creating a monitor", err, connect.CodeNotFound)
	for what, f := range map[string]*customerv1.MonitorFields{
		"no triggers":             {Name: "x", Kind: "issue", Issue: &customerv1.IssueMonitorRule{}},
		"an unknown trigger":      {Name: "x", Kind: "issue", Issue: &customerv1.IssueMonitorRule{Triggers: []string{"new", "solar"}}},
		"frequency without count": {Name: "x", Kind: "issue", Issue: &customerv1.IssueMonitorRule{Triggers: []string{"frequency"}}},
		"a guardrail on issues":   {Name: "x", Kind: "issue", PauseDeployments: true, Issue: &customerv1.IssueMonitorRule{Triggers: []string{"new"}}},
		"errors as a number":      {Name: "x", Kind: "metric", Metric: &customerv1.MetricMonitorRule{Dataset: "errors", Measure: "count", WindowMinutes: 60, Above: true, Critical: 5}},
		"a bad filter":            {Name: "x", Kind: "metric", Metric: &customerv1.MetricMonitorRule{Dataset: "sessions", Measure: "crash_free", Query: "colour:red", WindowMinutes: 60, Critical: 98}},
		"warning after critical":  {Name: "x", Kind: "metric", Metric: &customerv1.MetricMonitorRule{Dataset: "sessions", Measure: "crash_free", WindowMinutes: 60, Critical: 98, Warning: ptr(97.0)}},
		"a one-minute window":     {Name: "x", Kind: "metric", Metric: &customerv1.MetricMonitorRule{Dataset: "sessions", Measure: "crash_free", WindowMinutes: 1, Critical: 98}},
		"a stranger's member":     {Name: "x", Kind: "issue", EmailTo: []string{uuid.NewString()}, Issue: &customerv1.IssueMonitorRule{Triggers: []string{"new"}}},
		"a bad member ID":         {Name: "x", Kind: "issue", EmailTo: []string{"owner"}, Issue: &customerv1.IssueMonitorRule{Triggers: []string{"new"}}},
	} {
		_, err = create(owner, org, f)
		wantCode(t, what, err, connect.CodeInvalidArgument)
	}

	// Slack channels: owners and admins add them; the URL is sealed and never returned.
	hook := "https://hooks.slack.com/services/T000/B000/" + strings.Repeat("x", 24)
	_, err = webhooksClient(srv, dev).CreateSlackChannel(ctx, req(&customerv1.CreateSlackChannelRequest{OrganizationId: org, Name: "#mobile", Url: hook}))
	wantCode(t, "a developer adding a Slack channel", err, connect.CodePermissionDenied)
	_, err = webhooksClient(srv, owner).CreateSlackChannel(ctx, req(&customerv1.CreateSlackChannelRequest{OrganizationId: org, Name: "#mobile", Url: "https://evil.example.com/services/x"}))
	wantCode(t, "a Slack channel on another host", err, connect.CodeInvalidArgument)
	slack, err := webhooksClient(srv, owner).CreateSlackChannel(ctx, req(&customerv1.CreateSlackChannelRequest{OrganizationId: org, Name: "#mobile", Url: hook}))
	if err != nil || strings.Contains(slack.Msg.String(), "hooks.slack.com") {
		t.Fatalf("slack channel = %v, %v", slack, err)
	}
	slackID := slack.Msg.GetData().GetChannel().GetId()
	if n := countInOrg(t, org, "SELECT count(*) FROM slack_channels WHERE position(convert_to('hooks.slack.com', 'UTF8') IN url_sealed) > 0"); n != 0 {
		t.Fatal("the Slack URL is stored in clear")
	}

	// Editing: the version guards against lost edits; the kind can't change.
	f := issueRule()
	f.Name = "New issues"
	up, err := monitoringClient(srv, dev).UpdateMonitor(ctx, req(&customerv1.UpdateMonitorRequest{OrganizationId: org, AppId: app, Id: issueMon.GetId(), Version: 1, Fields: f}))
	if err != nil || up.Msg.GetData().GetMonitor().GetVersion() != 2 {
		t.Fatalf("update = %v, %v", up, err)
	}
	_, err = monitoringClient(srv, owner).UpdateMonitor(ctx, req(&customerv1.UpdateMonitorRequest{OrganizationId: org, AppId: app, Id: issueMon.GetId(), Version: 1, Fields: f}))
	wantCode(t, "a stale save", err, connect.CodeAborted)
	_, err = monitoringClient(srv, owner).UpdateMonitor(ctx, req(&customerv1.UpdateMonitorRequest{OrganizationId: org, AppId: app, Id: issueMon.GetId(), Version: 2,
		Fields: &customerv1.MonitorFields{Name: "x", Kind: "metric", Metric: &customerv1.MetricMonitorRule{Dataset: "sessions", Measure: "crash_free", WindowMinutes: 60, Critical: 98}}}))
	wantCode(t, "changing the kind", err, connect.CodeInvalidArgument)

	// An issue monitor fires once for a new issue, then holds the issue in its quiet period.
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	token, _ := ans["token"].(string)
	send := func(records ...map[string]any) {
		t.Helper()
		code, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, token, newV7(t), records...))
		if code != 202 || a["invalid"] != float64(0) {
			t.Fatalf("records = %d %v", code, a)
		}
	}
	boom := func() map[string]any {
		return monitorRecord(t, "error", jsError("CheckoutError", "card declined", jsFrame("pay", "src/pay.ts", 3)))
	}
	send(boom())
	drain(t)
	evaluate(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_monitor_firings WHERE level = 'fired' AND reason = 'new' AND issue_type = 'CheckoutError' AND sent = 1"); n != 1 {
		t.Fatalf("%d new-issue firings", n)
	}
	if n := countInOrg(t, org, `SELECT count(*) FROM email_alert_deliveries d JOIN webhook_events e ON e.org_id = d.org_id AND e.id = d.event_id
		WHERE e.type = 'monitor.fired' AND d.identity_id = $1`, ownerID); n != 1 {
		t.Fatalf("%d monitor emails to the owner", n)
	}
	evaluate(t)
	send(boom(), boom())
	drain(t)
	evaluate(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_monitor_firings"); n != 1 {
		t.Fatalf("%d firings; a second look and the quiet period should add none", n)
	}

	// A number monitor with the guardrail: crash-free sessions on production.
	approver := newCustomer(t, "approver")
	join(t, srv, owner, org, approver, customerv1.Role_ROLE_APPROVER)
	dep := createDeployment(t, srv, s, s.update, "production", 10000)
	approve(t, srv, approver, s, dep)
	depID := dep["id"].(string)
	rollout(t, srv, s, depID, 10000)
	crash, err := create(owner, org, &customerv1.MonitorFields{Name: "Crash-free, production", Kind: "metric", SlackIds: []string{slackID}, PauseDeployments: true,
		Metric: &customerv1.MetricMonitorRule{Dataset: "sessions", Measure: "crash_free", Query: "channel:production", WindowMinutes: 60, Critical: 90, Warning: ptr(95.0), MinRows: 3}})
	if err != nil {
		t.Fatal(err)
	}
	// Sessions as ingest-api stores them, many installations' worth without the per-installation rate limit.
	sessions := func(status string, n int) {
		t.Helper()
		for range n {
			hash := uuid.New()
			if err := execInTenant(pool(t, ingestURL), uuid.MustParse(org), `INSERT INTO app_sessions (org_id, app_id, started_day, id, started_at,
				installation_hash, platform, verified, foreground, app_version, app_build, channel, debug, status)
				VALUES ($1, $2, ((now() - interval '1 minute') AT TIME ZONE 'UTC')::date, $3, now() - interval '1 minute', $4, 'android', true, true, '4.2.0', '1', 'production', false, $5)`,
				org, app, uuid.New(), hash[:], status); err != nil {
				t.Fatal(err)
			}
		}
	}
	sessions("crashed", 2)
	drain(t)
	evaluate(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_monitor_firings WHERE monitor_id = $1", crash.GetId()); n != 0 {
		t.Fatal("fired on fewer sessions than the minimum sample")
	}
	sessions("started", 1)
	drain(t)
	evaluate(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM deployments WHERE id = $1 AND state = 'paused'", depID); n != 1 {
		t.Fatal("the guardrail didn't pause the production deployment")
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'deployment.monitor_pause' AND actor_type = 'system' AND target_id = $1", depID); n != 1 {
		t.Fatal("the guardrail's pause isn't audited")
	}

	// The Slack post goes to the channel's URL, with the alert's text.
	rcv := newReceiver(t)
	base := rcv.Client().Transport
	guard := testWebhookGuard(t)
	hooks := worker.Webhooks{Secrets: testSealer(t), Guard: guard, Client: &http.Client{Transport: toReceiver{rt: base, host: strings.TrimPrefix(rcv.URL, "https://")}}}
	if n, err := worker.DispatchSlack(ctx, pool(t, workerURL), hooks, "https://app.example.com", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || n < 1 {
		t.Fatalf("slack dispatch = %d, %v", n, err)
	}
	posted := false
	for _, r := range rcv.take() {
		posted = posted || r.header.Get("Content-Type") == "application/json" && strings.Contains(string(r.body), "*Critical: Crash-free, production*") &&
			strings.Contains(string(r.body), "Paused: Update #")
	}
	if !posted {
		t.Fatal("no Slack post for the critical firing")
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM slack_deliveries WHERE state = 'succeeded'"); n != 1 {
		t.Fatal("the Slack delivery isn't recorded as sent")
	}

	// Healthy sessions resolve it once crash-free is back above the warning level.
	sessions("started", 39)
	drain(t)
	evaluate(t)

	// Everyone who reads monitoring sees the history, newest first.
	hist, err := monitoringClient(srv, viewer).ListMonitorFirings(ctx, req(&customerv1.ListMonitorFiringsRequest{OrganizationId: org, AppId: app, MonitorId: crash.GetId()}))
	if err != nil {
		t.Fatal(err)
	}
	fs := hist.Msg.GetData().GetFirings()
	if len(fs) != 2 || fs[0].GetLevel() != "resolved" || fs[1].GetLevel() != "critical" || fs[1].GetValue() > 67 || len(fs[1].GetPaused()) != 1 ||
		fs[1].GetPaused()[0].GetId() != depID || fs[1].GetPaused()[0].GetChannel() != "production" || fs[1].GetSent() != 1 {
		t.Fatalf("history = %v", fs)
	}
	all, err := monitoringClient(srv, viewer).ListMonitorFirings(ctx, req(&customerv1.ListMonitorFiringsRequest{OrganizationId: org, AppId: app, PageSize: 2}))
	if err != nil || len(all.Msg.GetData().GetFirings()) != 2 || all.Msg.GetData().GetNextPageToken() == "" {
		t.Fatalf("all firings = %v, %v", all, err)
	}
	list, err := monitoringClient(srv, viewer).ListMonitors(ctx, req(&customerv1.ListMonitorsRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(list.Msg.GetData().GetMonitors()) != 2 || list.Msg.GetData().GetMonitors()[0].GetLevel() != "ok" ||
		list.Msg.GetData().GetMonitors()[0].GetLastFiredTime() == nil {
		t.Fatalf("list = %v, %v", list, err)
	}

	// Tenancy, deletion and the audit trail.
	_, err = monitoringClient(srv, stranger).GetMonitor(ctx, req(&customerv1.GetMonitorRequest{OrganizationId: strangerOrg, AppId: app, Id: crash.GetId()}))
	wantCode(t, "reading another organization's monitor", err, connect.CodeNotFound)
	_, err = monitoringClient(srv, viewer).DeleteMonitor(ctx, req(&customerv1.DeleteMonitorRequest{OrganizationId: org, AppId: app, Id: crash.GetId()}))
	wantCode(t, "a viewer deleting", err, connect.CodePermissionDenied)
	if _, err := monitoringClient(srv, dev).DeleteMonitor(ctx, req(&customerv1.DeleteMonitorRequest{OrganizationId: org, AppId: app, Id: crash.GetId()})); err != nil {
		t.Fatal(err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_monitor_firings WHERE monitor_id = $1", crash.GetId()); n != 0 {
		t.Fatal("a deleted monitor kept its history")
	}
	for outcome, want := range map[string]int{"success": 5, "denied": 3} {
		if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action IN ('monitor.create', 'monitor.update', 'monitor.delete', 'slack.create') AND outcome = $1", outcome); n != want {
			t.Fatalf("%d monitor changes audited as %s, want %d", n, outcome, want)
		}
	}
	if _, err := webhooksClient(srv, owner).DeleteSlackChannel(ctx, req(&customerv1.DeleteSlackChannelRequest{OrganizationId: org, Id: slackID})); err != nil {
		t.Fatal(err)
	}
}
