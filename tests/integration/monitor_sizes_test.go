//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestBuildSizes covers S9 on the server (ADR-0055): size summaries from CI
// with symbols:write, checked, replaced per build, and listed newest first
// with the platform's previous build for comparison.
func TestBuildSizes(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Sizes").GetId()
	app := newApp(t, srv, owner, org, slugFor("size")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	token := mintToken(t, srv, owner, org, "apps:read", "symbols:write")
	readOnly := mintToken(t, srv, owner, org, "apps:read")
	put := func(tok, platform, version, build string, download int64, files ...map[string]any) int {
		t.Helper()
		if files == nil {
			files = []map[string]any{}
		}
		code, _ := rest(t, srv, "PUT", "/v1/apps/"+app+"/sizes", tok, map[string]any{"platform": platform, "appVersion": version, "appBuild": build,
			"format": map[string]string{"android": "apk", "ios": "ipa"}[platform], "download": download, "install": download * 2,
			"categories": []map[string]any{{"name": "Code", "download": download, "install": download * 2}}, "files": files})
		return code
	}
	if code := put(readOnly, "android", "4.1.0", "411", 100); code != 403 {
		t.Fatalf("a token without symbols:write = %d, want 403", code)
	}
	if code := put(token, "android", "4.1.0", "411", -1); code != 400 {
		t.Fatalf("a negative size = %d, want 400", code)
	}
	if code := put(token, "android", "4.1.0", "411", 40_000_000); code != 200 {
		t.Fatalf("first upload = %d", code)
	}
	time.Sleep(10 * time.Millisecond)
	if code := put(token, "ios", "4.2.0", "7", 30_000_000); code != 200 {
		t.Fatalf("ios upload = %d", code)
	}
	time.Sleep(10 * time.Millisecond)
	if code := put(token, "android", "4.2.0", "412", 41_000_000, map[string]any{"name": "lib/arm64-v8a/libapp.so", "download": 6_000_000, "install": 12_000_000}); code != 200 {
		t.Fatalf("second upload = %d", code)
	}
	if code := put(token, "android", "4.2.0", "412", 41_500_000); code != 200 {
		t.Fatalf("replacing upload = %d", code)
	}
	r, err := monitoringClient(srv, viewer).ListBuildSizes(ctx, req(&customerv1.ListBuildSizesRequest{OrganizationId: org, AppId: app}))
	if err != nil {
		t.Fatal(err)
	}
	b := r.Msg.GetData().GetBuilds()
	if len(b) != 3 || b[0].GetAppBuild() != "412" || b[0].GetDownload() != 41_500_000 || b[0].GetPrevBuild() != "411" || b[0].GetPrevDownload() != 40_000_000 {
		t.Fatalf("builds = %v", b)
	}
	if b[1].GetPlatform() != "ios" || b[1].GetPrevDownload() != -1 || b[1].GetPrevBuild() != "" {
		t.Fatalf("the iOS build's previous = %v", b[1])
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'monitoring.build_size' AND outcome = 'success'"); n != 4 {
		t.Fatalf("%d audited uploads, want 4", n)
	}
}
