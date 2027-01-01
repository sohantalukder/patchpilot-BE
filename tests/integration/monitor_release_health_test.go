//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// rollupHealth runs the worker's release health job now, as pp_worker.
func rollupHealth(t *testing.T) int {
	t.Helper()
	n, err := worker.RollupReleaseHealth(context.Background(), pool(t, workerURL))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestReleaseHealth covers S2 (ADR-0049): ingest marking errored sessions and
// dirty days, the worker's recompute counting each session once by its final
// status, crash-free sessions and installations, adoption and stages, the
// release page's days, OTA split, new issues and session length, filters,
// tenancy, and deleting an installation's rows.
func TestReleaseHealth(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Health").GetId()
	app := newApp(t, srv, owner, org, slugFor("rh")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	strangerOrg := newOrgFor(t, orgClient(srv, stranger), "Elsewhere").GetId()
	if _, err := monitoringClient(srv, owner).SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}

	// One batch is one session of one installation, on version.
	installs := map[string]string{}
	session := func(installation, version string, records ...map[string]any) string {
		t.Helper()
		token, ok := installs[installation]
		if !ok {
			_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, version, ""))
			token, _ = ans["token"].(string)
			installs[installation] = token
		}
		id := newV7(t)
		b := monitorBatch(t, org, app, installation, token, id, records...)
		b["sessions"].([]any)[0].(map[string]any)["code"] = map[string]any{"appVersion": version, "appBuild": "1"}
		if code, a, _ := postMonitor(t, in, "/v1/monitor/records", b); code != 202 || a["invalid"] != float64(0) {
			t.Fatalf("records = %d %v", code, a)
		}
		return id
	}
	status := func(s string, ms int) map[string]any {
		return monitorRecord(t, "session", map[string]any{"status": s, "durationMs": ms})
	}
	handled := monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured",
		"exceptions": []any{map[string]any{"type": "TimeoutError", "language": "dart", "frames": []any{}}}})

	a, b, c, d := "install-"+uuid.NewString()[:8], "install-"+uuid.NewString()[:8], "install-"+uuid.NewString()[:8], "install-"+uuid.NewString()[:8]
	first := session(a, "4.2.0", monitorRecord(t, "session", map[string]any{"status": "started"}), status("ok", 120_000))
	session(b, "4.2.0", monitorRecord(t, "session", map[string]any{"status": "started"}), handled, status("ok", 3_000))
	session(c, "4.2.0", monitorRecord(t, "session", map[string]any{"status": "started"}), status("crashed", 10_000))
	session(d, "4.3.0", monitorRecord(t, "session", map[string]any{"status": "started"}), status("ok", 60_000))
	if n := countInOrg(t, org, "SELECT count(*) FROM app_sessions WHERE errored"); n != 1 {
		t.Fatalf("%d errored sessions, want the one with a handled error", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_release_dirty_days"); n != 1 {
		t.Fatalf("%d dirty days, want today's", n)
	}
	drain(t)
	if n := rollupHealth(t); n < 1 {
		t.Fatal("no day recomputed")
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_release_dirty_days"); n != 0 {
		t.Fatal("the recomputed day is still dirty")
	}
	if n := countInOrg(t, org, "SELECT sum(sessions)::int FROM app_release_days WHERE app_version = '4.2.0'"); n != 3 {
		t.Fatalf("%d sessions of 4.2.0", n)
	}

	list := func(p person, f *customerv1.HealthFilter) ([]*customerv1.ReleaseHealth, error) {
		res, err := monitoringClient(srv, p).ListReleaseHealth(ctx, req(&customerv1.ListReleaseHealthRequest{OrganizationId: org, AppId: app, Filter: f}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData().GetReleases(), nil
	}
	rel, err := list(viewer, nil)
	if err != nil || len(rel) != 2 || rel[0].GetVersion() != "4.3.0" || rel[1].GetVersion() != "4.2.0" {
		t.Fatalf("releases = %v, %v", rel, err)
	}
	old := rel[1]
	if old.GetSessions() != 3 || old.GetErrored() != 1 || old.GetCrashed() != 1 || old.GetAbnormal() != 0 || old.GetInstallations() != 3 ||
		old.GetCrashedInstallations() != 1 || old.GetRecentSessions() != 3 || old.GetAdoption() != 0.75 || old.GetStage() != "adopted" ||
		old.GetNewIssues() != 1 || old.GetPlatforms()[0] != "android" {
		t.Fatalf("4.2.0 = %v", old)
	}
	if rel[0].GetAdoption() != 0.25 || rel[0].GetStage() != "adopted" || rel[0].GetCrashed() != 0 {
		t.Fatalf("4.3.0 = %v", rel[0])
	}
	if r, err := list(viewer, &customerv1.HealthFilter{Platform: "ios"}); err != nil || len(r) != 0 {
		t.Fatalf("iOS releases = %v, %v", r, err)
	}
	if r, err := list(viewer, &customerv1.HealthFilter{Channel: "staging"}); err != nil || len(r) != 0 {
		t.Fatalf("staging releases = %v, %v", r, err)
	}
	_, err = list(viewer, &customerv1.HealthFilter{Days: 91})
	wantCode(t, "a 91-day period", err, connect.CodeInvalidArgument)
	_, err = monitoringClient(srv, stranger).ListReleaseHealth(ctx, req(&customerv1.ListReleaseHealthRequest{OrganizationId: strangerOrg, AppId: app}))
	wantCode(t, "another organization's releases", err, connect.CodeNotFound)

	// The release page.
	get := func(version string) (*customerv1.GetReleaseHealthData, error) {
		res, err := monitoringClient(srv, viewer).GetReleaseHealth(ctx, req(&customerv1.GetReleaseHealthRequest{OrganizationId: org, AppId: app, Version: version}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData(), nil
	}
	page, err := get("4.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.GetDays()) != 1 || page.GetDays()[0].GetSessions() != 3 || page.GetDays()[0].GetCrashed() != 1 ||
		len(page.GetUpdates()) != 1 || page.GetUpdates()[0].GetUpdateId() != "" || page.GetUpdates()[0].GetSessions() != 3 ||
		len(page.GetIssues()) != 1 || page.GetIssues()[0].GetType() != "TimeoutError" {
		t.Fatalf("4.2.0 page = %v", page)
	}
	// Ended lengths 3 s, 10 s and 2 min: the median falls in the 10 s to 30 s bucket.
	if p50 := page.GetDurationP50Ms(); p50 < 10_000 || p50 > 30_000 || page.DurationP90Ms == nil {
		t.Fatalf("lengths = %v, %v", page.DurationP50Ms, page.DurationP90Ms)
	}
	_, err = get("9.9.9")
	wantCode(t, "a release without sessions", err, connect.CodeNotFound)

	// A later batch ends a counted session as crashed: the day is recounted and the session counts once, as crashed.
	again := monitorBatch(t, org, app, a, installs[a], first, status("crashed", 130_000))
	again["sessions"].([]any)[0].(map[string]any)["code"] = map[string]any{"appVersion": "4.2.0", "appBuild": "1"}
	if code, r, _ := postMonitor(t, in, "/v1/monitor/records", again); code != 202 || r["invalid"] != float64(0) {
		t.Fatalf("records = %d %v", code, r)
	}
	rollupHealth(t)
	if n := countInOrg(t, org, "SELECT sum(sessions)::int * 10 + sum(crashed)::int FROM app_release_days WHERE app_version = '4.2.0'"); n != 32 {
		t.Fatalf("sessions*10+crashed = %d, want 3 sessions with 2 crashed", n)
	}

	// Deleting an installation's data deletes its release rows and recounts its days without it.
	if code, _, _ := postMonitor(t, in, "/v1/monitor/delete", monitorConfig(org, app, c, "4.2.0", installs[c])); code != 202 {
		t.Fatalf("delete = %d", code)
	}
	if _, err := worker.DeleteInstallations(ctx, pool(t, workerURL)); err != nil {
		t.Fatal(err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_release_dirty_days"); n != 1 {
		t.Fatal("the deleted installation's day wasn't queued for a recount")
	}
	rollupHealth(t)
	if n := countInOrg(t, org, "SELECT sum(sessions)::int * 10 + sum(crashed)::int FROM app_release_days WHERE app_version = '4.2.0'"); n != 21 {
		t.Fatalf("sessions*10+crashed = %d after deleting the crashed installation, want 2 sessions with 1 crashed", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_release_installations WHERE app_version = '4.2.0'"); n != 2 {
		t.Fatalf("%d installation rows of 4.2.0 after deleting one of three", n)
	}
}
