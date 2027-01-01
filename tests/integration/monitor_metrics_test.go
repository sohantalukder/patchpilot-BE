//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestCustomMetrics covers S8 on the server (ADR-0053): metric records
// checked and stored with their session, scrubbing rules on their tags, the
// Explore metrics dataset and its measures, the app's metric names, and a
// number monitor on a metric.
func TestCustomMetrics(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Metrics").GetId()
	app := newApp(t, srv, owner, org, slugFor("met")).GetId()
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	if _, err := mon.SetScrubRules(ctx, req(&customerv1.SetScrubRulesRequest{OrganizationId: org, AppId: app, Rules: "key: email"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	metric := func(name, typ string, value float64, unit string, tags map[string]any) map[string]any {
		f := map[string]any{"name": name, "type": typ, "value": value}
		if unit != "" {
			f["unit"] = unit
		}
		if tags != nil {
			f["tags"] = tags
		}
		return monitorRecord(t, "metric", f)
	}
	var records []map[string]any
	for _, v := range []float64{100, 200, 300, 400, 1000} {
		records = append(records, metric("checkout.total_ms", "distribution", v, "ms", map[string]any{"plan": "pro", "email": "a@b.example"}))
	}
	records = append(records, metric("cart.items_added", "counter", 3, "", nil), metric("cart.items_added", "counter", 2, "", nil),
		metric("cache.size", "gauge", 12, "mb", nil), metric("bad name", "counter", 1, "", nil), metric("cart.items_added", "counter", -1, "", nil))
	c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), records...))
	if c != 202 || a["accepted"] != float64(8) || a["invalid"] != float64(2) {
		t.Fatalf("records = %d %v, want 8 accepted and 2 invalid", c, a)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_metrics WHERE app_id = $1 AND app_version = '4.2.0' AND tags ? 'email'", app); n != 0 {
		t.Fatal("a scrubbed tag was kept")
	}

	run := func(measure, groupBy, query string) *customerv1.RunExploreData {
		t.Helper()
		r, err := mon.RunExplore(ctx, req(&customerv1.RunExploreRequest{OrganizationId: org, AppId: app,
			Spec: &customerv1.ExploreSpec{Dataset: "metrics", Measure: measure, GroupBy: groupBy, Query: query, Days: 1}}))
		if err != nil {
			t.Fatalf("explore %s %s %q: %v", measure, groupBy, query, err)
		}
		return r.Msg.GetData()
	}
	if g := run("p95", "release", "name:checkout.total_ms plan:pro").GetGroups(); len(g) != 1 || g[0].GetGroup() != "4.2.0" || g[0].GetValue() < 800 || g[0].GetRows() != 5 {
		t.Fatalf("p95 by release = %v", g)
	}
	if g := run("sum", "", "name:cart.items_added").GetGroups(); len(g) != 1 || g[0].GetValue() != 5 {
		t.Fatalf("counter sum = %v", g)
	}
	if g := run("last", "", "type:gauge").GetGroups(); len(g) != 1 || g[0].GetValue() != 12 {
		t.Fatalf("gauge last = %v", g)
	}
	if g := run("count", "name", "").GetGroups(); len(g) != 3 {
		t.Fatalf("count by name = %v", g)
	}
	_, err := mon.RunExplore(ctx, req(&customerv1.RunExploreRequest{OrganizationId: org, AppId: app,
		Spec: &customerv1.ExploreSpec{Dataset: "metrics", Measure: "crash_free", Days: 1}}))
	wantCode(t, "a sessions measure on metrics", err, connect.CodeInvalidArgument)

	names, err := mon.ListMetricNames(ctx, req(&customerv1.ListMetricNamesRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(names.Msg.GetData().GetMetrics()) != 3 {
		t.Fatalf("metric names = %v, %v", names, err)
	}
	seen := map[string]string{}
	for _, m := range names.Msg.GetData().GetMetrics() {
		seen[m.GetName()] = m.GetType() + "/" + m.GetUnit()
	}
	if seen["checkout.total_ms"] != "distribution/ms" || seen["cache.size"] != "gauge/mb" || seen["cart.items_added"] != "counter/" {
		t.Fatalf("metric names = %v", seen)
	}

	if _, err := mon.CreateMonitor(ctx, req(&customerv1.CreateMonitorRequest{OrganizationId: org, AppId: app, Fields: &customerv1.MonitorFields{
		Name: "Slow checkout", Kind: "metric", EmailTo: []string{owner.ID.String()},
		Metric: &customerv1.MetricMonitorRule{Dataset: "metrics", Measure: "p95", Query: "name:checkout.total_ms", WindowMinutes: 60, Above: true, Critical: 800}}})); err != nil {
		t.Fatalf("a metric monitor on metrics: %v", err)
	}
}
