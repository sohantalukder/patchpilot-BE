//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// TestSpanIntake covers U5's first slice (ADR-0045): the trace sample rate in
// the config answer, spans stored with their known data only, the trace of a
// log and an error, and spans deleted with an installation's records.
func TestSpanIntake(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner := newCustomer(t, "owner")
	org := newFreeOrgFor(t, orgClient(srv, owner), "Spans").GetId()
	app := newApp(t, srv, owner, org, slugFor("sp")).GetId()
	if _, err := monitoringClient(srv, owner).SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	if got := ans["capture"].(map[string]any)["traces"]; got != float64(0) {
		t.Fatalf("traces by default = %v, want 0", got)
	}
	ownerExec(t, org, "UPDATE app_monitoring_settings SET trace_sample_rate = 0.25 WHERE app_id = $1", app)
	_, ans, _ = postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	if got := ans["capture"].(map[string]any)["traces"]; got != 0.25 {
		t.Fatalf("traces = %v, want 0.25", got)
	}
	tok := ans["token"].(string)

	const trace, root, call = "4bf92f3577b34da6a3ce929d0e0e4736", "a3ce929d0e0e4736", "00f067aa0ba902b7"
	ref := map[string]any{"traceId": trace, "spanId": call}
	span := func(id, parent, op, desc string, ms int, status string, data map[string]any) map[string]any {
		s := map[string]any{"traceId": trace, "spanId": id, "op": op, "description": desc, "durationMs": ms, "status": status}
		if parent != "" {
			s["parentSpanId"] = parent
		}
		if data != nil {
			s["data"] = data
		}
		return monitorRecord(t, "span", s)
	}
	c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t),
		span(root, "", "ui.load", "CheckoutPage", 640, "ok", nil),
		span(call, root, "http.client", "POST /v1/checkout", 30000, "deadline_exceeded", map[string]any{"http.method": "POST", "http.host": "API.example.com", "http.url": "https://x/?t=1"}),
		monitorRecord(t, "span", map[string]any{"traceId": trace, "spanId": root, "op": "db.query", "description": "x", "durationMs": 1, "status": "ok"}),
		monitorRecord(t, "log", map[string]any{"severity": "error", "body": "timed out", "trace": ref}),
		monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured", "trace": ref,
			"exceptions": []any{map[string]any{"type": "CheckoutTimeout", "language": "dart", "frames": []any{}}}})))
	if c != 202 || a["accepted"] != float64(4) || a["invalid"] != float64(1) {
		t.Fatalf("records = %d %v, want 4 accepted and the unknown op invalid", c, a)
	}
	drain(t)
	q := func(query string) int {
		t.Helper()
		return countInOrg(t, org, query, app)
	}
	if n := q("SELECT count(*)::int FROM app_spans WHERE app_id = $1 AND trace_id = '" + trace + "'"); n != 2 {
		t.Fatalf("%d spans stored", n)
	}
	if n := q(`SELECT count(*)::int FROM app_spans WHERE app_id = $1 AND span_id = '` + call + `' AND parent_span_id = '` + root + `'
		AND data = '{"http.method": "POST", "http.host": "api.example.com"}'::jsonb AND app_version = '4.2.0' AND channel = 'production'`); n != 1 {
		t.Fatalf("the HTTP span wasn't stored with its cleaned data")
	}
	if n := q("SELECT count(*)::int FROM app_log_records WHERE app_id = $1 AND trace_id = '" + trace + "' AND span_id = '" + call + "'"); n != 1 {
		t.Fatalf("the log's trace wasn't stored")
	}
	if n := q("SELECT count(*)::int FROM app_error_events WHERE app_id = $1 AND trace_id = '" + trace + "' AND span_id = '" + call + "'"); n != 1 {
		t.Fatalf("the error's trace wasn't stored")
	}
	if n := q("SELECT coalesce(sum(n), 0)::int FROM monitor_ingest_daily WHERE app_id = $1 AND kind = 'span' AND outcome = 'accepted'"); n != 2 {
		t.Fatalf("%d spans counted", n)
	}

	// Spans may use 40% of the daily cap: with 3,999 of the free 10,000 used, one more span fits and the next is refused.
	ownerExec(t, org, "UPDATE monitor_ingest_daily SET n = n + 3995 WHERE app_id = $1 AND kind = 'span' AND outcome = 'accepted'", app)
	c, a, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t),
		span("1111111111111111", root, "custom", "one more", 5, "ok", nil), span("2222222222222222", root, "custom", "over", 5, "ok", nil),
		monitorRecord(t, "log", map[string]any{"severity": "info", "body": "logs still fit"})))
	if c != 202 || a["accepted"] != float64(2) || a["refused"] != float64(1) {
		t.Fatalf("records at the span share = %d %v, want 2 accepted (a span and the log) and 1 refused", c, a)
	}

	if code, _, _ := postMonitor(t, in, "/v1/monitor/delete", monitorConfig(org, app, installation, "4.2.0", tok)); code != 202 {
		t.Fatalf("delete = %d", code)
	}
	if _, err := worker.DeleteInstallations(ctx, pool(t, workerURL)); err != nil {
		t.Fatal(err)
	}
	if n := q("SELECT count(*)::int FROM app_spans WHERE app_id = $1"); n != 0 {
		t.Fatalf("%d spans left after deleting the installation", n)
	}
}
