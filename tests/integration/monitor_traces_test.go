//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestTraces covers U5's API (ADR-0045): the trace sample rate setting and who
// may change it, a trace's spans, errors and logs from GetTrace, and the trace
// IDs on an issue's event and a log line.
func TestTraces(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Traces").GetId()
	app := newApp(t, srv, owner, org, slugFor("tr")).GetId()
	newOrgFor(t, orgClient(srv, stranger), "Elsewhere")
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}

	setRate := func(p person, rate float32) error {
		_, err := monitoringClient(srv, p).SetTraceSampleRate(ctx, req(&customerv1.SetTraceSampleRateRequest{OrganizationId: org, AppId: app, Rate: rate}))
		return err
	}
	wantCode(t, "a viewer setting the rate", setRate(viewer, 0.5), connect.CodePermissionDenied)
	wantCode(t, "a rate over 1", setRate(owner, 1.5), connect.CodeInvalidArgument)
	wantCode(t, "a negative rate", setRate(owner, -0.1), connect.CodeInvalidArgument)
	wantCode(t, "another organization setting the rate", setRate(stranger, 0.5), connect.CodeNotFound)
	if err := setRate(owner, 0.5); err != nil {
		t.Fatal(err)
	}
	setup, err := mon.GetMonitoringSetup(ctx, req(&customerv1.GetMonitoringSetupRequest{OrganizationId: org, AppId: app}))
	if err != nil || setup.Msg.GetData().GetTraceSampleRate() != 0.5 {
		t.Fatalf("setup = %v, %v", setup, err)
	}
	if got := auditOutcomes(t, uuid.MustParse(org), "monitoring.trace_rate"); got != "denied,success" && got != "success,denied" {
		t.Fatalf("rate audit = %q", got)
	}

	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	if got := ans["capture"].(map[string]any)["traces"]; got != 0.5 {
		t.Fatalf("traces in the config answer = %v", got)
	}
	const trace, root, call = "4bf92f3577b34da6a3ce929d0e0e4736", "a3ce929d0e0e4736", "00f067aa0ba902b7"
	ref := map[string]any{"traceId": trace, "spanId": call}
	c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, ans["token"].(string), newV7(t),
		monitorRecord(t, "span", map[string]any{"traceId": trace, "spanId": root, "op": "ui.load", "description": "CheckoutPage", "durationMs": 640, "status": "ok"}),
		monitorRecord(t, "span", map[string]any{"traceId": trace, "spanId": call, "parentSpanId": root, "op": "http.client", "description": "POST /v1/checkout",
			"durationMs": 30000, "status": "deadline_exceeded", "data": map[string]any{"http.method": "POST", "http.status_code": 504}}),
		monitorRecord(t, "log", map[string]any{"severity": "error", "body": "checkout timed out", "trace": ref}),
		monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured", "trace": ref,
			"exceptions": []any{map[string]any{"type": "CheckoutTimeout", "message": "timed out", "language": "dart", "frames": []any{}}}})))
	if c != 202 || a["accepted"] != float64(4) {
		t.Fatalf("records = %d %v", c, a)
	}
	drain(t)

	get := func(p person, id string) (*customerv1.GetTraceData, error) {
		r, err := monitoringClient(srv, p).GetTrace(ctx, req(&customerv1.GetTraceRequest{OrganizationId: org, AppId: app, TraceId: id}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData(), nil
	}
	d, err := get(viewer, trace)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.GetSpans()) != 2 || d.GetSpans()[0].GetOp() != "ui.load" || d.GetSpans()[1].GetParentSpanId() != root ||
		d.GetSpans()[1].GetData()["http.status_code"] != "504" || d.GetSpans()[1].GetDurationMs() != 30000 || d.GetSpans()[1].GetAppVersion() != "4.2.0" ||
		d.GetSpans()[1].GetDevice()["model"] != "Pixel 8" || len(d.GetSpans()[1].GetInstallation()) != 16 || d.GetTruncated() {
		t.Fatalf("spans = %v", d.GetSpans())
	}
	if e := d.GetErrors(); len(e) != 1 || e[0].GetSpanId() != call || e[0].GetType() != "CheckoutTimeout" || e[0].GetIssueNumber() == 0 {
		t.Fatalf("errors = %v", e)
	}
	if l := d.GetLogs(); len(l) != 1 || l[0].GetSpanId() != call || l[0].GetTraceId() != trace {
		t.Fatalf("logs = %v", l)
	}
	empty, err := get(viewer, "0000000000000000000000000000000f")
	if err != nil || len(empty.GetSpans())+len(empty.GetErrors())+len(empty.GetLogs()) != 0 {
		t.Fatalf("an unknown trace = %v, %v", empty, err)
	}
	_, err = get(owner, "NOT-A-TRACE")
	wantCode(t, "a bad trace ID", err, connect.CodeInvalidArgument)
	_, err = get(stranger, trace)
	wantCode(t, "another organization's trace", err, connect.CodeNotFound)

	number := d.GetErrors()[0].GetIssueNumber()
	ev, err := mon.ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: number}))
	if err != nil || len(ev.Msg.GetData().GetEvents()) != 1 || ev.Msg.GetData().GetEvents()[0].GetTraceId() != trace || ev.Msg.GetData().GetEvents()[0].GetSpanId() != call {
		t.Fatalf("event = %v, %v", ev, err)
	}
	logs, err := mon.ListLogs(ctx, req(&customerv1.ListLogsRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(logs.Msg.GetData().GetLogs()) != 1 || logs.Msg.GetData().GetLogs()[0].GetTraceId() != trace {
		t.Fatalf("logs = %v, %v", logs, err)
	}
}
