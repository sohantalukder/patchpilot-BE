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

// TestProfiles covers S13 on the server (ADR-0058): the profile rate and who
// sets it, profile records checked and stored, the newest profiles and self
// time per function, one profile's samples, and deletion with the
// installation's data.
func TestProfiles(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, dev := newCustomer(t, "owner"), newCustomer(t, "dev")
	org := newOrgFor(t, orgClient(srv, owner), "Profiles").GetId()
	app := newApp(t, srv, owner, org, slugFor("prof")).GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	_, err := monitoringClient(srv, dev).SetProfileSampleRate(ctx, req(&customerv1.SetProfileSampleRateRequest{OrganizationId: org, AppId: app, Rate: 1}))
	wantCode(t, "a developer setting the profile rate", err, connect.CodePermissionDenied)
	if _, err := mon.SetProfileSampleRate(ctx, req(&customerv1.SetProfileSampleRateRequest{OrganizationId: org, AppId: app, Rate: 0.5})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	if caps := ans["capture"].(map[string]any); caps["profiles"] != float64(0.5) {
		t.Fatalf("capture = %v, want profiles 0.5", caps)
	}
	frames := []any{map[string]any{"function": "com.acme.Checkout.onCreate", "file": "Checkout.kt", "line": 40, "inApp": true},
		map[string]any{"function": "android.view.LayoutInflater.inflate"}, map[string]any{"function": "com.acme.Cart.bind", "inApp": true}}
	profile := func(samples ...map[string]any) map[string]any {
		list := make([]any, len(samples))
		for i, s := range samples {
			list[i] = s
		}
		return monitorRecord(t, "profile", map[string]any{"traceId": "0123456789abcdef0123456789abcdef", "screen": "Checkout", "frames": frames, "samples": list})
	}
	good := profile(map[string]any{"t": 0, "stack": []int{1, 0}}, map[string]any{"t": 10, "stack": []int{1, 0}}, map[string]any{"t": 20, "stack": []int{2, 0}},
		map[string]any{"t": 30, "stack": []int{2, 0}})
	bad := profile(map[string]any{"t": 0, "stack": []int{9}})
	if c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), good, bad)); c != 202 || a["accepted"] != float64(1) || a["invalid"] != float64(1) {
		t.Fatalf("records = %d %v, want a stack pointing past the frames invalid", c, a)
	}
	sum, err := monitoringClient(srv, dev).GetProfiles(ctx, req(&customerv1.GetProfilesRequest{OrganizationId: org, AppId: app, Screen: "Checkout", Days: 1}))
	if err != nil {
		t.Fatal(err)
	}
	d := sum.Msg.GetData()
	if len(d.GetProfiles()) != 1 || d.GetProfiles()[0].GetDurationMs() != 30 || d.GetTotalMs() != 40 || len(d.GetFunctions()) != 2 ||
		d.GetFunctions()[0].GetSelfMs() != 20 {
		t.Fatalf("profiles = %v", d)
	}
	_, err = mon.GetProfiles(ctx, req(&customerv1.GetProfilesRequest{OrganizationId: org, AppId: app, Days: 31}))
	wantCode(t, "31 days of profiles", err, connect.CodeInvalidArgument)
	one, err := mon.GetPerformanceProfile(ctx, req(&customerv1.GetPerformanceProfileRequest{OrganizationId: org, AppId: app, Id: d.GetProfiles()[0].GetId()}))
	if err != nil || len(one.Msg.GetData().GetFrames()) != 3 || len(one.Msg.GetData().GetSamples()) != 4 || one.Msg.GetData().GetInfo().GetScreen() != "Checkout" {
		t.Fatalf("profile = %v, %v", one, err)
	}
	if code, _, _ := postMonitor(t, in, "/v1/monitor/delete", monitorConfig(org, app, installation, "4.2.0", tok)); code != 202 {
		t.Fatalf("delete = %d", code)
	}
	if _, err := worker.DeleteInstallations(ctx, pool(t, workerURL)); err != nil {
		t.Fatal(err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_profiles WHERE app_id = $1", app); n != 0 {
		t.Fatalf("%d profiles after the installation's data was deleted", n)
	}
}
