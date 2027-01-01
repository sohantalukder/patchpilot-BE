//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestBuildPackages covers build packages (ADR-0042 §6): CI uploads them with
// symbols:write, a new upload replaces the list, the console reads them by
// build, and tokens without the scope, other organizations, bad lists and
// oversized bodies are refused.
func TestBuildPackages(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Packages").GetId()
	app := newApp(t, srv, owner, org, slugFor("pkg")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	token := mintToken(t, srv, owner, org, "apps:read", "symbols:write")
	readOnly := mintToken(t, srv, owner, org, "apps:read")
	stranger := newCustomer(t, "stranger")
	otherOrg := newOrgFor(t, orgClient(srv, stranger), "Elsewhere").GetId()
	strangerToken := mintToken(t, srv, stranger, otherOrg, "apps:read", "symbols:write")

	upload := func(tok string, packages any) (int, map[string]any) {
		return rest(t, srv, "PUT", "/v1/apps/"+app+"/packages", tok, map[string]any{"platform": "android", "appVersion": "4.2.0", "appBuild": "412", "packages": packages})
	}
	two := []any{map[string]any{"name": "dio", "version": "5.8.0"}, map[string]any{"name": "flutter", "version": "0.0.0"}, map[string]any{"name": "dio", "version": "5.8.0"}}
	if code, _ := upload(readOnly, two); code != 403 {
		t.Fatalf("upload without symbols:write = %d, want 403", code)
	}
	if code, _ := upload(strangerToken, two); code != 404 {
		t.Fatalf("upload to another organization's app = %d, want 404", code)
	}
	if code, body := upload(token, two); code != 200 || body["packages"] != float64(2) {
		t.Fatalf("upload = %d %v, want 2 distinct packages", code, body)
	}
	if code, _ := upload(token, []any{}); code != 400 {
		t.Fatalf("an empty list = %d, want 400", code)
	}
	if code, _ := upload(token, []any{map[string]any{"name": "x‮", "version": "1"}}); code != 400 {
		t.Fatalf("a name with a direction override = %d, want 400", code)
	}
	var many []any
	for i := range 2001 {
		many = append(many, map[string]any{"name": fmt.Sprintf("p%d", i), "version": "1"})
	}
	if code, _ := upload(token, many); code != 400 {
		t.Fatalf("2,001 packages = %d, want 400", code)
	}
	if code, _ := upload(token, []any{map[string]any{"name": strings.Repeat("a", 214), "version": strings.Repeat("1", 64)}, map[string]any{"name": "pad", "version": strings.Repeat("x", 2<<20)}}); code != 413 {
		t.Fatalf("a body over 1 MiB = %d, want 413", code)
	}

	get := func(p person, build string) (*customerv1.GetBuildPackagesData, error) {
		r, err := monitoringClient(srv, p).GetBuildPackages(ctx, req(&customerv1.GetBuildPackagesRequest{OrganizationId: org, AppId: app, Platform: "android", AppVersion: "4.2.0", AppBuild: build}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData(), nil
	}
	d, err := get(viewer, "412")
	if err != nil || len(d.GetPackages()) != 2 || d.GetPackages()[0].GetName() != "dio" || d.GetUpdateTime() == nil {
		t.Fatalf("packages = %v, %v", d, err)
	}
	_, err = get(viewer, "413")
	wantCode(t, "another build", err, connect.CodeNotFound)
	_, err = get(stranger, "412")
	wantCode(t, "a non-member", err, connect.CodeNotFound)

	if code, _ := upload(token, []any{map[string]any{"name": "dio", "version": "5.9.0"}}); code != 200 {
		t.Fatalf("a second upload = %d", code)
	}
	if d, err := get(owner, "412"); err != nil || len(d.GetPackages()) != 1 || d.GetPackages()[0].GetVersion() != "5.9.0" {
		t.Fatalf("after the second upload = %v, %v, want it replaced", d, err)
	}
}
