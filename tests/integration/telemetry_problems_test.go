//go:build integration

package integration

import (
	"context"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestFailedDevices covers insights slice 2: an update's installations sorted
// into problems from their raw events, listed with filters and paging, and one
// installation's history, for any member and no other organization.
func TestFailedDevices(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, developer, stranger := newCustomer(t, "owner"), newCustomer(t, "developer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Failed devices").GetId()
	join(t, srv, owner, org, developer, customerv1.Role_ROLE_DEVELOPER)
	strangerOrg := newOrgFor(t, orgClient(srv, stranger), "Elsewhere").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	now := time.Now().UTC()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	recorded(t, dl, eventBatch(s, "install-aaaa", ev("update_downloaded", s.update, ago(3*time.Hour), ""),
		ev("update_started", s.update, ago(2*time.Hour), ""), ev("update_healthy", s.update, ago(time.Hour), "")), 3)
	recorded(t, dl, eventBatch(s, "install-bbbb", ev("update_downloaded", s.update, ago(3*time.Hour), ""),
		ev("update_started", s.update, ago(2*time.Hour), ""), ev("update_rolled_back", s.update, ago(time.Hour), "unhealthy")), 3)
	withDevice := func(b map[string]any) map[string]any { b["osVersion"], b["sdkVersion"] = "15.1", "0.2.0"; return b }
	recorded(t, dl, withDevice(eventBatch(s, "install-cccc", ev("session_start", "", ago(4*time.Hour), ""),
		ev("update_download_failed", s.update, ago(3*time.Hour), "digest"), ev("update_download_failed", s.update, ago(2*time.Hour), "network"))), 3)
	// Only major.minor: a patch level is refused, and so is anything not a version.
	for _, bad := range []map[string]any{{"osVersion": "15.1.2"}, {"sdkVersion": "latest"}} {
		b := eventBatch(s, "install-zzzz", ev("session_start", "", ago(time.Hour), ""))
		for k, v := range bad {
			b[k] = v
		}
		if code, _ := postEvents(t, dl, b); code != http.StatusBadRequest {
			t.Fatalf("batch with %v = %d, want 400", bad, code)
		}
	}
	recorded(t, dl, eventBatch(s, "install-dddd", ev("update_downloaded", s.update, ago(50*time.Hour), ""),
		ev("update_started", s.update, ago(49*time.Hour), "")), 2)
	recorded(t, dl, eventBatch(s, "install-ffff", ev("update_downloaded", s.update, ago(time.Hour), "")), 1)
	// Older than devices may report: written straight into the table.
	if err := execInTenant(pool(t, ownerURL), uuid.MustParse(org),
		`INSERT INTO device_events (org_id, app_id, event_id, installation_id, platform, runtime_id, channel, type, update_id, occurred_at)
		 VALUES ($1, $2, $3, 'install-eeee', 'android', $4, 'production', 'update_downloaded', $5, now() - interval '8 days')`,
		org, s.app, uuid.New(), s.runtime, s.update); err != nil {
		t.Fatal(err)
	}
	// A recent failed re-download keeps it in the window: downloaded long ago, never started.
	recorded(t, dl, eventBatch(s, "install-eeee", ev("update_download_failed", s.update, ago(time.Hour), "storage")), 1)

	c := analyticsClient(srv, developer)
	counts, err := c.GetUpdateProblems(ctx, req(&customerv1.GetUpdateProblemsRequest{OrganizationId: org, AppId: s.app, UpdateId: s.update}))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int32{}
	for _, p := range counts.Msg.GetData().GetCounts() {
		got[p.GetProblem()] = p.GetInstallations()
	}
	want := map[string]int32{"rollback.unhealthy": 1, "download.network": 1, "stuck.unconfirmed": 1, "stuck.not_started": 1}
	if len(got) != len(want) || got["rollback.unhealthy"] != 1 || got["download.network"] != 1 || got["stuck.unconfirmed"] != 1 || got["stuck.not_started"] != 1 {
		t.Fatalf("problems = %v, want %v", got, want)
	}

	list := func(problem, prefix string, size int32, token string) *customerv1.ListProblemDevicesData {
		t.Helper()
		res, err := c.ListProblemDevices(ctx, req(&customerv1.ListProblemDevicesRequest{OrganizationId: org, AppId: s.app, UpdateId: s.update,
			Problem: problem, InstallationPrefix: prefix, PageSize: size, PageToken: token}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetData()
	}
	if d := list("download", "", 0, "").GetDevices(); len(d) != 1 || d[0].GetInstallationId() != "install-cccc" || d[0].GetTries() != 2 || d[0].GetProblem() != "download.network" ||
		d[0].GetOsVersion() != "15.1" || d[0].GetSdkVersion() != "0.2.0" {
		t.Fatalf("download problems = %v", d)
	}
	if all := list("", "", 0, ""); len(all.GetDevices()) != 4 || len(all.GetRuntimes()) != 1 || all.GetRuntimes()[0].GetId() != s.runtime {
		t.Fatalf("all problems = %v", all)
	}
	if d := list("", "install-b", 0, "").GetDevices(); len(d) != 1 || d[0].GetInstallationId() != "install-bbbb" || d[0].GetOsVersion() != "" {
		t.Fatalf("prefix install-b = %v", d)
	}
	if d := list("", "install_", 0, "").GetDevices(); len(d) != 0 {
		t.Fatalf("an underscore matched as a wildcard: %v", d)
	}
	first := list("", "", 2, "")
	second := list("", "", 2, first.GetNextPageToken())
	if len(first.GetDevices()) != 2 || first.GetNextPageToken() == "" || len(second.GetDevices()) != 2 || second.GetNextPageToken() != "" ||
		second.GetDevices()[0].GetInstallationId() == first.GetDevices()[0].GetInstallationId() {
		t.Fatalf("pages = %v then %v", first, second)
	}

	tl, err := c.GetInstallationTimeline(ctx, req(&customerv1.GetInstallationTimelineRequest{OrganizationId: org, AppId: s.app, InstallationId: "install-cccc"}))
	if err != nil {
		t.Fatal(err)
	}
	ev := tl.Msg.GetData().GetEvents()
	if len(ev) != 3 || ev[0].GetError() != "network" || ev[0].GetOsVersion() != "15.1" || ev[1].GetError() != "digest" || ev[2].GetType() != "session_start" || ev[2].GetUpdateId() != "" ||
		ev[0].GetUpdateNumber() == 0 || len(tl.Msg.GetData().GetRuntimes()) != 1 {
		t.Fatalf("timeline = %v", tl.Msg.GetData())
	}

	_, err = c.ListProblemDevices(ctx, req(&customerv1.ListProblemDevicesRequest{OrganizationId: org, AppId: s.app, UpdateId: s.update, Problem: "download'--"}))
	wantCode(t, "an unknown problem filter", err, connect.CodeInvalidArgument)
	_, err = c.GetInstallationTimeline(ctx, req(&customerv1.GetInstallationTimelineRequest{OrganizationId: org, AppId: s.app, InstallationId: "x"}))
	wantCode(t, "a malformed installation ID", err, connect.CodeInvalidArgument)
	sc := analyticsClient(srv, stranger)
	_, err = sc.GetUpdateProblems(ctx, req(&customerv1.GetUpdateProblemsRequest{OrganizationId: strangerOrg, AppId: s.app, UpdateId: s.update}))
	wantCode(t, "another organization's update problems", err, connect.CodeNotFound)
	_, err = sc.GetInstallationTimeline(ctx, req(&customerv1.GetInstallationTimelineRequest{OrganizationId: strangerOrg, AppId: s.app, InstallationId: "install-cccc"}))
	wantCode(t, "another organization's installation", err, connect.CodeNotFound)
}
