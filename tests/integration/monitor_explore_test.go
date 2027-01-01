//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestExplore covers U6 (ADR-0046): each dataset's measures, groups and
// filters over real records, the per-bucket series, bad specs, who may run it,
// and saved queries.
func TestExplore(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Explore").GetId()
	app := newApp(t, srv, owner, org, slugFor("ex")).GetId()
	newOrgFor(t, orgClient(srv, stranger), "Elsewhere")
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	send := func(installation string, records ...map[string]any) {
		t.Helper()
		_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
		c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, ans["token"].(string), newV7(t), records...))
		if c != 202 || a["invalid"] != float64(0) {
			t.Fatalf("records = %d %v", c, a)
		}
	}
	errRec := func(typ string, handled bool, tags map[string]any) map[string]any {
		e := map[string]any{"handled": handled, "mechanism": "captured", "exceptions": []any{map[string]any{"type": typ, "language": "dart", "frames": []any{}}}}
		if tags != nil {
			e["tags"] = tags
		}
		return monitorRecord(t, "error", e)
	}
	span := func(id, op, desc string, ms int, status string) map[string]any {
		return monitorRecord(t, "span", map[string]any{"traceId": "4bf92f3577b34da6a3ce929d0e0e4736", "spanId": id, "op": op, "description": desc, "durationMs": ms, "status": status})
	}
	a, b := "install-"+uuid.NewString()[:8], "install-"+uuid.NewString()[:8]
	send(a, errRec("CartError", false, map[string]any{"flavor": "beta"}), errRec("CartError", false, map[string]any{"flavor": "beta"}), errRec("TimeoutError", true, nil),
		monitorRecord(t, "log", map[string]any{"severity": "error", "body": "boom", "attributes": map[string]any{"tier": "gold"}}),
		monitorRecord(t, "log", map[string]any{"severity": "info", "body": "ok"}),
		span("00f067aa0ba902b1", "http.client", "GET /v1/cart", 100, "ok"), span("00f067aa0ba902b2", "http.client", "GET /v1/cart", 200, "ok"),
		span("00f067aa0ba902b3", "http.client", "POST /v1/pay", 900, "error"), span("00f067aa0ba902b4", "ui.load", "CartPage", 50, "ok"),
		monitorRecord(t, "session", map[string]any{"status": "started"}))
	send(b, errRec("CartError", false, nil), monitorRecord(t, "log", map[string]any{"severity": "error", "body": "boom again"}),
		monitorRecord(t, "session", map[string]any{"status": "started"}), monitorRecord(t, "session", map[string]any{"status": "crashed", "durationMs": 1000}))
	drain(t)

	run := func(p person, spec *customerv1.ExploreSpec) (*customerv1.RunExploreData, error) {
		r, err := monitoringClient(srv, p).RunExplore(ctx, req(&customerv1.RunExploreRequest{OrganizationId: org, AppId: app, Spec: spec}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData(), nil
	}
	groups := func(spec *customerv1.ExploreSpec) map[string]float64 {
		t.Helper()
		d, err := run(viewer, spec)
		if err != nil {
			t.Fatalf("%v: %v", spec, err)
		}
		out := map[string]float64{}
		for _, g := range d.GetGroups() {
			out[g.GetGroup()] = g.GetValue()
		}
		return out
	}
	check := func(name string, got, want map[string]float64) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s = %v, want %v", name, got, want)
			return
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s = %v, want %v", name, got, want)
				return
			}
		}
	}
	check("errors by type", groups(&customerv1.ExploreSpec{Dataset: "errors", Measure: "count", GroupBy: "type", Days: 7}), map[string]float64{"CartError": 3, "TimeoutError": 1})
	check("installations by type", groups(&customerv1.ExploreSpec{Dataset: "errors", Measure: "installations", GroupBy: "type", Days: 7}), map[string]float64{"CartError": 2, "TimeoutError": 1})
	check("fatal errors by tag", groups(&customerv1.ExploreSpec{Dataset: "errors", Measure: "count", GroupBy: "tag:flavor", Query: "level:fatal", Days: 7}), map[string]float64{"beta": 2, "": 1})
	check("errors by level", groups(&customerv1.ExploreSpec{Dataset: "errors", Measure: "count", GroupBy: "level", Query: "device:\"Pixel 8\" release:4.2.0", Days: 7}), map[string]float64{"fatal": 3, "error": 1})
	check("logs by severity", groups(&customerv1.ExploreSpec{Dataset: "logs", Measure: "count", GroupBy: "severity", Days: 1}), map[string]float64{"error": 2, "info": 1})
	check("logs by attribute", groups(&customerv1.ExploreSpec{Dataset: "logs", Measure: "count", GroupBy: "attr:tier", Query: "severity:error", Days: 1}), map[string]float64{"gold": 1, "": 1})
	check("slowest HTTP span by description", groups(&customerv1.ExploreSpec{Dataset: "spans", Measure: "max", GroupBy: "description", Query: "op:http.client", Days: 1}), map[string]float64{"GET /v1/cart": 200, "POST /v1/pay": 900})
	check("average span", groups(&customerv1.ExploreSpec{Dataset: "spans", Measure: "avg", GroupBy: "", Query: "op:http.client !status:error", Days: 1}), map[string]float64{"": 150})
	check("spans by status", groups(&customerv1.ExploreSpec{Dataset: "spans", Measure: "count", GroupBy: "status", Days: 1}), map[string]float64{"ok": 3, "error": 1})
	check("crash-free sessions", groups(&customerv1.ExploreSpec{Dataset: "sessions", Measure: "crash_free", Days: 8}), map[string]float64{"": 50})
	check("sessions by status", groups(&customerv1.ExploreSpec{Dataset: "sessions", Measure: "count", GroupBy: "status", Days: 8}), map[string]float64{"started": 1, "crashed": 1})

	d, err := run(owner, &customerv1.ExploreSpec{Dataset: "errors", Measure: "count", GroupBy: "type", Days: 2})
	if err != nil || d.GetInterval() != "hour" || len(d.GetPoints()) == 0 || d.GetPoints()[0].GetTime() == nil {
		t.Fatalf("hourly series = %v, %v", d, err)
	}
	if d, _ = run(owner, &customerv1.ExploreSpec{Dataset: "errors", Measure: "count", Days: 14}); d.GetInterval() != "day" {
		t.Fatalf("interval for 14 days = %q", d.GetInterval())
	}
	for name, spec := range map[string]*customerv1.ExploreSpec{
		"an unknown dataset":       {Dataset: "profiles", Measure: "count", Days: 1},
		"a span measure on errors": {Dataset: "errors", Measure: "p95", Days: 1},
		"nine days of sessions":    {Dataset: "sessions", Measure: "count", Days: 9},
		"a bad filter":             {Dataset: "spans", Measure: "count", Query: "op:db", Days: 1},
		"no spec":                  nil,
	} {
		_, err := run(owner, spec)
		wantCode(t, name, err, connect.CodeInvalidArgument)
	}
	_, err = run(stranger, &customerv1.ExploreSpec{Dataset: "errors", Measure: "count", Days: 1})
	wantCode(t, "another organization", err, connect.CodeNotFound)

	// Saved queries are the caller's own.
	saved, err := monitoringClient(srv, viewer).SaveExploreQuery(ctx, req(&customerv1.SaveExploreQueryRequest{OrganizationId: org, AppId: app, Name: " Slow calls ",
		Spec: &customerv1.ExploreSpec{Dataset: "spans", Measure: "p95", GroupBy: "description", Query: "op:http.client", Days: 7}}))
	if err != nil || saved.Msg.GetData().GetQuery().GetName() != "Slow calls" {
		t.Fatalf("save = %v, %v", saved, err)
	}
	_, err = mon.SaveExploreQuery(ctx, req(&customerv1.SaveExploreQueryRequest{OrganizationId: org, AppId: app, Name: "Bad", Spec: &customerv1.ExploreSpec{Dataset: "spans", Measure: "count", Days: 91}}))
	wantCode(t, "saving a bad query", err, connect.CodeInvalidArgument)
	list := func(p person) []*customerv1.SavedExploreQuery {
		t.Helper()
		r, err := monitoringClient(srv, p).ListExploreQueries(ctx, req(&customerv1.ListExploreQueriesRequest{OrganizationId: org, AppId: app}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Msg.GetData().GetQueries()
	}
	if q := list(viewer); len(q) != 1 || q[0].GetSpec().GetMeasure() != "p95" || q[0].GetSpec().GetDays() != 7 {
		t.Fatalf("viewer's queries = %v", q)
	}
	if q := list(owner); len(q) != 0 {
		t.Fatalf("owner sees another member's queries: %v", q)
	}
	id := saved.Msg.GetData().GetQuery().GetId()
	_, err = mon.DeleteExploreQuery(ctx, req(&customerv1.DeleteExploreQueryRequest{OrganizationId: org, AppId: app, Id: id}))
	wantCode(t, "deleting another member's query", err, connect.CodeNotFound)
	if _, err := monitoringClient(srv, viewer).DeleteExploreQuery(ctx, req(&customerv1.DeleteExploreQueryRequest{OrganizationId: org, AppId: app, Id: id})); err != nil {
		t.Fatal(err)
	}
}
