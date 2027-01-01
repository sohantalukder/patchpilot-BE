//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestVitals covers S5 on the server (ADR-0050): frame counts kept on screen
// loads, the three performance issues made at intake and grouped like errors,
// at medium priority and outside the record count, and the Performance tab's
// starts, screens and calls with its filters and tenancy.
func TestVitals(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Vitals").GetId()
	app := newApp(t, srv, owner, org, slugFor("vt")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	strangerOrg := newOrgFor(t, orgClient(srv, stranger), "Elsewhere").GetId()
	if _, err := monitoringClient(srv, owner).SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	ownerExec(t, org, "UPDATE app_monitoring_settings SET trace_sample_rate = 1 WHERE app_id = $1", app)
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)

	const trace, root = "4bf92f3577b34da6a3ce929d0e0e4736", "a3ce929d0e0e4736"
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
	records := []map[string]any{
		span(root, "", "ui.load", "CheckoutPage", 900, "ok", map[string]any{"frames.total": 120, "frames.slow": 6, "frames.frozen": 1}),
		span("b3ce929d0e0e4736", root, "app.start.cold", "Cold start", 6_200, "ok", nil),
	}
	for i := range 5 {
		status := "ok"
		if i == 0 {
			status = "error"
		}
		records = append(records, span(fmt.Sprintf("c%015x", i+1), root, "http.client", "GET /v1/price", 40+10*i, status, map[string]any{"http.host": "api.example.com"}))
	}
	c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), records...))
	if c != 202 || a["accepted"] != float64(7) {
		t.Fatalf("records = %d %v, want the 7 spans accepted and the findings not counted", c, a)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_error_inbox WHERE record->>'mechanism' = 'performance'"); n != 3 {
		t.Fatalf("%d performance findings in the inbox, want 3", n)
	}
	drain(t)
	if n := countInOrg(t, org, `SELECT count(*) FROM app_issues WHERE app_id = $1 AND mechanism = 'performance' AND priority = 'medium'
		AND type IN ('FrozenFrames', 'SlowColdStart', 'RepeatedHttpCall')`, app); n != 3 {
		t.Fatalf("%d performance issues, want 3 at medium priority", n)
	}
	// The same findings again join their issues.
	c, _, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t),
		span("d3ce929d0e0e4736", "", "ui.load", "CheckoutPage", 700, "ok", map[string]any{"frames.total": 80, "frames.slow": 0, "frames.frozen": 2})))
	if c != 202 {
		t.Fatalf("records = %d", c)
	}
	drain(t)
	if n := countInOrg(t, org, "SELECT events FROM app_issues WHERE app_id = $1 AND type = 'FrozenFrames'", app); n != 2 {
		t.Fatalf("FrozenFrames events = %d, want 2", n)
	}

	get := func(p person, r *customerv1.GetVitalsRequest) (*customerv1.GetVitalsData, error) {
		r.OrganizationId, r.AppId = org, app
		res, err := monitoringClient(srv, p).GetVitals(ctx, req(r))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData(), nil
	}
	v, err := get(viewer, &customerv1.GetVitalsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.GetStarts()) != 2 || v.GetStarts()[0].GetVersion() != "" || v.GetStarts()[0].GetOp() != "app.start.cold" || v.GetStarts()[0].GetP95Ms() != 6200 ||
		v.GetStarts()[1].GetVersion() != "4.2.0" {
		t.Fatalf("starts = %v", v.GetStarts())
	}
	if len(v.GetScreens()) != 1 || v.GetScreens()[0].GetLoads() != 2 || v.GetScreens()[0].GetFrames() != 200 || v.GetScreens()[0].GetSlowFrames() != 6 ||
		v.GetScreens()[0].GetFrozenFrames() != 3 {
		t.Fatalf("screens = %v", v.GetScreens())
	}
	if len(v.GetCalls()) != 1 || v.GetCalls()[0].GetHost() != "api.example.com" || v.GetCalls()[0].GetCalls() != 5 || v.GetCalls()[0].GetFailed() != 1 {
		t.Fatalf("calls = %v", v.GetCalls())
	}
	if v, err := get(viewer, &customerv1.GetVitalsRequest{Platform: "ios"}); err != nil || len(v.GetScreens()) != 0 {
		t.Fatalf("iOS = %v, %v", v, err)
	}
	if v, err := get(viewer, &customerv1.GetVitalsRequest{Version: "9.9.9"}); err != nil || len(v.GetStarts()) != 0 {
		t.Fatalf("another release = %v, %v", v, err)
	}
	_, err = get(viewer, &customerv1.GetVitalsRequest{Days: 31})
	wantCode(t, "a 31-day period", err, connect.CodeInvalidArgument)
	_, err = monitoringClient(srv, stranger).GetVitals(ctx, req(&customerv1.GetVitalsRequest{OrganizationId: strangerOrg, AppId: app}))
	wantCode(t, "another organization's vitals", err, connect.CodeNotFound)
}
