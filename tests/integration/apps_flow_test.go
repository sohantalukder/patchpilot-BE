//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

func TestRegisterAppsReleasesAndDistinctRuntimes(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Releases").GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	app := newApp(t, srv, owner, org, slugFor("shop"))

	got, err := appClient(srv, viewer).GetApp(ctx, req(&customerv1.GetAppRequest{OrganizationId: org, AppId: app.GetId()}))
	if err != nil {
		t.Fatal(err)
	}
	channels := map[string]bool{}
	for _, c := range got.Msg.GetData().GetApp().GetChannels() {
		channels[c.GetName()] = c.GetProtected()
	}
	if len(channels) != 2 || !channels["production"] || channels["staging"] {
		t.Fatalf("channels = %v, want protected production and unprotected staging", channels)
	}

	token := mintToken(t, srv, owner, org, "apps:read", "releases:write")
	if code, body := rest(t, srv, "GET", "/v1/token", token, nil); code != 200 || body["organizationId"] != org {
		t.Fatalf("GET /v1/token = %d %v", code, body)
	}
	if code, body := rest(t, srv, "GET", "/v1/apps", token, nil); code != 200 || len(body["apps"].([]any)) != 1 {
		t.Fatalf("GET /v1/apps = %d %v", code, body)
	}

	path := "/v1/apps/" + app.GetId() + "/releases"
	android := inputs(fingerprint.Android)
	code, first := rest(t, srv, "POST", path, token, release("android", "1.0.0", "1", android))
	if code != 201 || first["newRuntime"] != true {
		t.Fatalf("first android release = %d %v", code, first)
	}
	rel := first["release"].(map[string]any)
	if rel["fingerprint"] != fingerprint.Of(android) || rel["createdBy"] != "api_token" {
		t.Fatalf("release = %v; fingerprint must be the server's own computation", rel)
	}

	code, second := rest(t, srv, "POST", path, token, release("android", "1.0.1", "2", android))
	if code != 201 || second["newRuntime"] != false || second["release"].(map[string]any)["runtimeId"] != rel["runtimeId"] {
		t.Fatalf("same runtime must be reused: %d %v", code, second)
	}
	code, ios := rest(t, srv, "POST", path, token, release("ios", "1.0.0", "1", inputs(fingerprint.IOS)))
	if code != 201 || ios["release"].(map[string]any)["fingerprint"] == rel["fingerprint"] {
		t.Fatalf("ios must get its own runtime: %d %v", code, ios)
	}
	if code, body := rest(t, srv, "POST", path, token, release("android", "1.0.0", "1", android)); code != 409 {
		t.Fatalf("duplicate release = %d %v, want 409", code, body)
	}
	nativeChange := inputs(fingerprint.Android, func(in *fingerprint.Inputs) { in.NativeSourceDigest = "c" + in.NativeSourceDigest[1:] })
	if code, body := rest(t, srv, "POST", path, token, release("android", "1.1.0", "3", nativeChange)); code != 201 || body["newRuntime"] != true {
		t.Fatalf("a native change must register a new runtime: %d %v", code, body)
	}

	runtimes, err := appClient(srv, viewer).ListRuntimes(ctx, req(&customerv1.ListRuntimesRequest{OrganizationId: org, AppId: app.GetId()}))
	if err != nil || len(runtimes.Msg.GetData().GetRuntimes()) != 3 {
		t.Fatalf("runtimes = %v, %v; want 3 (android, android after native change, ios)", runtimes, err)
	}
	releases, err := appClient(srv, viewer).ListReleases(ctx, req(&customerv1.ListReleasesRequest{OrganizationId: org, AppId: app.GetId()}))
	if err != nil || len(releases.Msg.GetData().GetReleases()) != 4 || !releases.Msg.GetData().GetReleases()[0].GetRegisteredByToken() {
		t.Fatalf("releases = %v, %v", releases, err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action IN ('app.create', 'release.register', 'runtime.register') AND outcome = 'success'"); n != 1+4+3 {
		t.Fatalf("audit events = %d, want 8", n)
	}
}

func TestAppRegistrationRules(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, dev := newCustomer(t, "owner"), newCustomer(t, "dev")
	org := newOrgFor(t, orgClient(srv, owner), "Rules").GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	slug := slugFor("dup")
	newApp(t, srv, owner, org, slug)

	android := func(id string) []*customerv1.AppPlatform {
		return []*customerv1.AppPlatform{{Platform: customerv1.Platform_PLATFORM_ANDROID, StoreId: id}}
	}
	cases := map[string]struct {
		who  person
		in   *customerv1.CreateAppRequest
		code connect.Code
	}{
		"duplicate slug": {owner, &customerv1.CreateAppRequest{OrganizationId: org, Name: "x", Slug: slug, Platforms: android("com.a.b")}, connect.CodeAlreadyExists},
		"bad slug":       {owner, &customerv1.CreateAppRequest{OrganizationId: org, Name: "x", Slug: "Bad Slug", Platforms: android("com.a.b")}, connect.CodeInvalidArgument},
		"no platforms":   {owner, &customerv1.CreateAppRequest{OrganizationId: org, Name: "x", Slug: "no-platforms"}, connect.CodeInvalidArgument},
		"bad store id":   {owner, &customerv1.CreateAppRequest{OrganizationId: org, Name: "x", Slug: "bad-store", Platforms: android("not a bundle id")}, connect.CodeInvalidArgument},
		"same platform twice": {owner, &customerv1.CreateAppRequest{OrganizationId: org, Name: "x", Slug: "twice",
			Platforms: append(android("com.a.b"), android("com.a.c")...)}, connect.CodeInvalidArgument},
		"developer can't create": {dev, &customerv1.CreateAppRequest{OrganizationId: org, Name: "x", Slug: "by-dev", Platforms: android("com.a.b")}, connect.CodePermissionDenied},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := appClient(srv, c.who).CreateApp(ctx, req(c.in))
			wantCode(t, name, err, c.code)
		})
	}
	if _, err := appClient(srv, dev).ListApps(ctx, req(&customerv1.ListAppsRequest{OrganizationId: org})); err != nil {
		t.Fatalf("a developer reads apps: %v", err)
	}
}
