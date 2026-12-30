//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestRollupCountsInstallationsOnceADay checks the P7 gate's "no double
// count": each installation counts once a day under its last session's
// update, funnel stages count distinct installations, retries and
// recomputes change nothing, late events land on their own day, and
// deleting an installation's data removes it from the recomputed days.
func TestRollupCountsInstallationsOnceADay(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, developer, stranger := newCustomer(t, "owner"), newCustomer(t, "developer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Rollups").GetId()
	join(t, srv, owner, org, developer, customerv1.Role_ROLE_DEVELOPER)
	newOrgFor(t, orgClient(srv, stranger), "Elsewhere")
	s := shipApp(t, srv, owner, org, newTrust(t), 1)

	now := time.Now().UTC()
	dayStart := now.Truncate(24 * time.Hour)
	at := func(sec int) time.Time { return dayStart.Add(time.Duration(sec) * time.Second) }
	today, yesterday, threeAgo := day(dayStart), day(dayStart.AddDate(0, 0, -1)), day(dayStart.AddDate(0, 0, -3))

	a := eventBatch(s, "install-aaaa",
		ev("session_start", "", dayStart.Add(-12*time.Hour), ""),
		ev("update_downloaded", s.update, at(1), ""),
		ev("session_start", s.update, at(2), ""),
		ev("update_started", s.update, at(2), ""),
		ev("session_start", s.update, at(3), ""),
		ev("update_healthy", s.update, at(3), ""),
	)
	recorded(t, dl, a, 6)
	b := eventBatch(s, "install-bbbb",
		ev("session_start", "", at(1), ""),
		ev("update_downloaded", s.update, at(1), ""),
		ev("session_start", s.update, at(4), ""),
		ev("update_started", s.update, at(4), ""),
		ev("update_rolled_back", s.update, at(5), "unhealthy"),
	)
	b["osVersion"], b["sdkVersion"] = "15.2", "0.2.0"
	recorded(t, dl, b, 5)
	recorded(t, dl, eventBatch(s, "install-cccc",
		ev("session_start", "", at(1), ""),
		ev("update_download_failed", s.update, at(1), "digest"),
		ev("update_download_failed", s.update, at(2), "network"),
	), 3)
	rollup(t)

	got, res := usage(t, srv, developer, s)
	if got[yesterday][""] != 1 || got[today][s.update] != 2 || got[today][""] != 1 || len(got[today]) != 2 {
		t.Fatalf("usage = %v, want yesterday 1 embedded; today 2 on the update and 1 embedded", got)
	}
	if res.GetData().GetComputeTime() == nil {
		t.Fatal("usage has no compute time after a rollup")
	}
	want := &customerv1.FunnelPoint{Downloaded: 2, DownloadFailed: 1, Started: 2, Healthy: 1, RolledBack: 1}
	if f := funnel(t, srv, developer, s, s.update); f.String() != want.String() {
		t.Fatalf("funnel = %v, want %v", f, want)
	}

	// The Insights tab: delivery added up over updates, installations per runtime.
	in, err := analyticsClient(srv, developer).GetAppInsights(ctx, req(&customerv1.GetAppInsightsRequest{OrganizationId: org, AppId: s.app, Days: 7}))
	if err != nil {
		t.Fatal(err)
	}
	var delivered customerv1.FunnelPoint
	for _, p := range in.Msg.GetData().GetDelivery() {
		if p.GetDay() == today {
			delivered.Downloaded += p.GetDownloaded()
			delivered.DownloadFailed += p.GetDownloadFailed()
			delivered.Started += p.GetStarted()
			delivered.Healthy += p.GetHealthy()
			delivered.RolledBack += p.GetRolledBack()
		}
	}
	if delivered.String() != want.String() {
		t.Fatalf("delivery today = %v, want %v", &delivered, want)
	}
	rts := in.Msg.GetData().GetRuntimes()
	byDay := map[string]int32{}
	for _, p := range in.Msg.GetData().GetRuntimePoints() {
		if len(rts) != 1 || p.GetRuntimeId() != rts[0].GetId() {
			t.Fatalf("runtime point %v not among runtimes %v", p, rts)
		}
		byDay[p.GetDay()] += p.GetInstallations()
	}
	if byDay[today] != 3 || byDay[yesterday] != 1 || rts[0].GetFrameworkVersion() == "" || len(rts[0].GetVersions()) == 0 {
		t.Fatalf("runtimes = %v, by day %v; want 3 today and 1 yesterday on one labelled runtime", rts, byDay)
	}

	// Reach: a, b and c started the app today; a also yesterday, which was its first day.
	reach := map[string]*customerv1.ReachPoint{}
	for _, p := range in.Msg.GetData().GetReach() {
		reach[p.GetDay()] = p
	}
	if r := reach[today]; r.GetActive_7D() != 3 || r.GetActive_28D() != 3 || r.GetNewInstallations() != 2 {
		t.Fatalf("reach today = %v, want 3 active over 7 and 28 days and 2 new", r)
	}
	if r := reach[yesterday]; r.GetActive_7D() != 1 || r.GetNewInstallations() != 1 {
		t.Fatalf("reach yesterday = %v, want 1 active and 1 new", r)
	}

	// Start times: five app starts in today's first UTC hour, one at noon yesterday.
	hours := map[string]int32{}
	for _, h := range in.Msg.GetData().GetHours() {
		hours[fmt.Sprintf("%s %02d", h.GetDay(), h.GetHour())] = h.GetSessions()
	}
	if hours[today+" 00"] != 5 || hours[yesterday+" 12"] != 1 || len(hours) != 2 {
		t.Fatalf("hours = %v, want 5 at %s 00 and 1 at %s 12", hours, today, yesterday)
	}

	// OS version, SDK version, channel, country and app version: once per installation a day; only install-bbbb
	// sent OS and SDK versions, loopback clients have no country, and only data SDKs send an app version.
	dims := map[string]int32{}
	for _, p := range in.Msg.GetData().GetDimensions() {
		dims[fmt.Sprintf("%s %s=%s", p.GetDay(), p.GetDimension(), p.GetValue())] += p.GetInstallations()
	}
	wantDims := map[string]int32{
		today + " os=": 2, today + " os=15.2": 1, today + " sdk=": 2, today + " sdk=0.2.0": 1, today + " channel=production": 3, today + " country=": 3,
		today + " app_version=": 3,
		yesterday + " os=":      1, yesterday + " sdk=": 1, yesterday + " channel=production": 1, yesterday + " country=": 1, yesterday + " app_version=": 1,
	}
	if fmt.Sprint(dims) != fmt.Sprint(wantDims) {
		t.Fatalf("dimensions = %v, want %v", dims, wantDims)
	}

	// Reasons: install-cccc failed once for digest and once for network; install-bbbb rolled back as unhealthy.
	reasons := map[string]int32{}
	for _, p := range in.Msg.GetData().GetErrors() {
		reasons[fmt.Sprintf("%s %s.%s", p.GetDay(), p.GetKind(), p.GetError())] += p.GetInstallations()
	}
	wantReasons := map[string]int32{today + " download_failed.digest": 1, today + " download_failed.network": 1, today + " rolled_back.unhealthy": 1}
	if fmt.Sprint(reasons) != fmt.Sprint(wantReasons) {
		t.Fatalf("reasons = %v, want %v", reasons, wantReasons)
	}

	// A retried batch and a second recompute change nothing.
	recorded(t, dl, a, 0)
	if err := execInTenant(pool(t, ownerURL), uuid.MustParse(org), "INSERT INTO telemetry_dirty_days (org_id, app_id, day) VALUES ($1, $2, $3::date)", org, s.app, today); err != nil {
		t.Fatal(err)
	}
	rollup(t)
	if again, _ := usage(t, srv, developer, s); again[today][s.update] != 2 || again[today][""] != 1 {
		t.Fatalf("usage after a recompute = %v, want unchanged", again)
	}

	// An installation that was offline for three days reports late.
	recorded(t, dl, eventBatch(s, "install-dddd", ev("session_start", "", dayStart.AddDate(0, 0, -3).Add(time.Hour), "")), 1)
	rollup(t)
	if late, _ := usage(t, srv, developer, s); late[threeAgo][""] != 1 {
		t.Fatalf("usage = %v, want the late session on %s", late, threeAgo)
	}

	// Privacy deletion: owners and admins only, then the days are recomputed.
	del := func(p person, installation string) (*connect.Response[customerv1.DeleteInstallationDataResponse], error) {
		return analyticsClient(srv, p).DeleteInstallationData(ctx, req(&customerv1.DeleteInstallationDataRequest{OrganizationId: org, AppId: s.app, InstallationId: installation}))
	}
	_, err = del(developer, "install-bbbb")
	wantCode(t, "developer deleting installation data", err, connect.CodePermissionDenied)
	_, err = del(stranger, "install-bbbb")
	wantCode(t, "another organization deleting installation data", err, connect.CodeNotFound)
	_, err = del(owner, "x")
	wantCode(t, "malformed installation ID", err, connect.CodeInvalidArgument)
	d, err := del(owner, "install-bbbb")
	if err != nil || d.Msg.GetData().GetDeletedEvents() != 5 {
		t.Fatalf("delete installation = %v %v, want 5 events", d, err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM telemetry_installations WHERE installation_hash = sha256(convert_to('install-bbbb', 'UTF8'))"); n != 0 {
		t.Fatal("the installation's first-seen record outlived its deletion")
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'telemetry.delete_installation' AND outcome = 'success'"); n != 1 {
		t.Fatalf("%d audit events for the deletion, want 1", n)
	}
	rollup(t)
	if after, _ := usage(t, srv, developer, s); after[today][s.update] != 1 || after[today][""] != 1 {
		t.Fatalf("usage after deleting install-bbbb = %v, want 1 on the update and 1 embedded", after)
	}
	want = &customerv1.FunnelPoint{Downloaded: 1, DownloadFailed: 1, Started: 1, Healthy: 1}
	if f := funnel(t, srv, developer, s, s.update); f.String() != want.String() {
		t.Fatalf("funnel after deletion = %v, want %v", f, want)
	}
}

// TestAnalyticsReadsAreTenantScoped keeps other organizations out of an app's numbers.
func TestAnalyticsReadsAreTenantScoped(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	startWorker(t)
	owner, stranger := newCustomer(t, "owner"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Scoped analytics").GetId()
	strangerOrg := newOrgFor(t, orgClient(srv, stranger), "Stranger org").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	c := analyticsClient(srv, stranger)

	_, err := c.GetAppUsage(ctx, req(&customerv1.GetAppUsageRequest{OrganizationId: org, AppId: s.app, Days: 7}))
	wantCode(t, "usage of another organization's app", err, connect.CodeNotFound)
	_, err = c.GetAppUsage(ctx, req(&customerv1.GetAppUsageRequest{OrganizationId: strangerOrg, AppId: s.app, Days: 7}))
	wantCode(t, "usage of another organization's app under one's own organization", err, connect.CodeNotFound)
	_, err = c.GetUpdateHealth(ctx, req(&customerv1.GetUpdateHealthRequest{OrganizationId: strangerOrg, AppId: s.app, UpdateId: s.update}))
	wantCode(t, "health of another organization's update", err, connect.CodeNotFound)
	_, err = c.GetAppInsights(ctx, req(&customerv1.GetAppInsightsRequest{OrganizationId: strangerOrg, AppId: s.app, Days: 7}))
	wantCode(t, "insights of another organization's app", err, connect.CodeNotFound)
	for _, days := range []int32{0, 731} {
		_, err = analyticsClient(srv, owner).GetAppUsage(ctx, req(&customerv1.GetAppUsageRequest{OrganizationId: org, AppId: s.app, Days: days}))
		wantCode(t, "usage period out of range", err, connect.CodeInvalidArgument)
	}
	res, err := analyticsClient(srv, owner).GetAppUsage(ctx, req(&customerv1.GetAppUsageRequest{OrganizationId: org, AppId: s.app, Days: 30}))
	if err != nil || len(res.Msg.GetData().GetPoints()) != 0 || res.Msg.GetData().GetComputeTime() != nil {
		t.Fatalf("usage before any report = %v %v, want empty with no compute time", res, err)
	}
}
