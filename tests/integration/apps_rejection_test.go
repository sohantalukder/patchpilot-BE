//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"
	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
)

func TestReleaseRegistrationRejectsWrongInputsAndScopes(t *testing.T) {
	srv := customerServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Reject").GetId()
	app := newApp(t, srv, owner, org, slugFor("rej"))
	androidOnly, err := appClient(srv, owner).CreateApp(context.Background(), req(&customerv1.CreateAppRequest{
		OrganizationId: org, Name: "Android only", Slug: slugFor("droid"),
		Platforms: []*customerv1.AppPlatform{{Platform: customerv1.Platform_PLATFORM_ANDROID, StoreId: "com.example.droid"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	token := mintToken(t, srv, owner, org, "apps:read", "releases:write")
	path := "/v1/apps/" + app.GetId() + "/releases"

	bad := map[string]map[string]any{
		"runtime for another platform": release("ios", "1.0.0", "1", inputs(fingerprint.Android)),
		"expo":                         release("android", "1.0.0", "1", inputs(fingerprint.Android, func(in *fingerprint.Inputs) { in.Framework = "expo" })),
		"older react native":           release("android", "1.0.0", "1", inputs(fingerprint.Android, func(in *fingerprint.Inputs) { in.FrameworkVersion = "0.88.0" })),
		"jsc":                          release("android", "1.0.0", "1", inputs(fingerprint.Android, func(in *fingerprint.Inputs) { in.Engine = "jsc" })),
		"old architecture":             release("android", "1.0.0", "1", inputs(fingerprint.Android, func(in *fingerprint.Inputs) { in.NewArchitecture = false })),
		"bad version":                  release("android", "1 0", "1", inputs(fingerprint.Android)),
	}
	for name, body := range bad {
		t.Run(name, func(t *testing.T) {
			if code, res := rest(t, srv, "POST", path, token, body); code != 400 {
				t.Fatalf("%s = %d %v, want 400", name, code, res)
			}
		})
	}

	forged := release("android", "1.0.0", "1", inputs(fingerprint.Android))
	forged["fingerprint"] = "rn1-" + "0000000000000000000000000000000000000000000000000000000000000000"
	if code, _ := rest(t, srv, "POST", path, token, forged); code != 400 {
		t.Fatalf("a client-sent fingerprint must be refused as an unknown field, got %d", code)
	}
	noIOS := "/v1/apps/" + androidOnly.Msg.GetApp().GetId() + "/releases"
	if code, _ := rest(t, srv, "POST", noIOS, token, release("ios", "1.0.0", "1", inputs(fingerprint.IOS))); code != 400 {
		t.Fatalf("an app without iOS must refuse an iOS release, got %d", code)
	}

	readOnly := mintToken(t, srv, owner, org, "apps:read")
	if code, _ := rest(t, srv, "POST", path, readOnly, release("android", "2.0.0", "9", inputs(fingerprint.Android))); code != 403 {
		t.Fatalf("apps:read alone must not register releases, got %d", code)
	}
	orgOnly := mintToken(t, srv, owner, org, "org:read")
	if code, _ := rest(t, srv, "GET", "/v1/apps", orgOnly, nil); code != 403 {
		t.Fatalf("org:read alone must not list apps, got %d", code)
	}
	if code, _ := rest(t, srv, "GET", "/v1/apps", "ppat_"+uuid.NewString(), nil); code != 401 {
		t.Fatalf("a malformed token must be 401, got %d", code)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'release.register' AND outcome = 'denied' AND actor_type = 'api_token'"); n != 1 {
		t.Fatalf("denied release registrations audited = %d, want 1", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM releases"); n != 0 {
		t.Fatalf("no rejected release may be stored, found %d", n)
	}
}

func TestTenantsCannotReachEachOthersAppsOrReleases(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	alice, bob := newCustomer(t, "alice"), newCustomer(t, "bob")
	orgA := newOrgFor(t, orgClient(srv, alice), "A").GetId()
	orgB := newOrgFor(t, orgClient(srv, bob), "B").GetId()
	appA := newApp(t, srv, alice, orgA, slugFor("a")).GetId()
	tokenA := mintToken(t, srv, alice, orgA, "apps:read", "releases:write")
	tokenB := mintToken(t, srv, bob, orgB, "apps:read", "releases:write")
	if code, _ := rest(t, srv, "POST", "/v1/apps/"+appA+"/releases", tokenA, release("android", "1.0.0", "1", inputs(fingerprint.Android))); code != 201 {
		t.Fatal("setup: alice registers a release")
	}

	for _, p := range []string{"/v1/apps/" + appA, "/v1/apps/" + appA + "/releases", "/v1/apps/" + appA + "/runtimes"} {
		if code, _ := rest(t, srv, "GET", p, tokenB, nil); code != 404 {
			t.Errorf("bob's token GET %s = %d, want 404", p, code)
		}
	}
	if code, _ := rest(t, srv, "POST", "/v1/apps/"+appA+"/releases", tokenB, release("android", "6.6.6", "6", inputs(fingerprint.Android))); code != 404 {
		t.Errorf("bob's token registering into alice's app = %d, want 404", code)
	}
	if code, body := rest(t, srv, "GET", "/v1/apps", tokenB, nil); code != 200 || len(body["apps"].([]any)) != 0 {
		t.Errorf("bob's token must list only org B's apps: %d %v", code, body)
	}

	bc := appClient(srv, bob)
	for name, call := range map[string]func() error{
		"get app via own org": func() error {
			_, err := bc.GetApp(ctx, req(&customerv1.GetAppRequest{OrganizationId: orgB, AppId: appA}))
			return err
		},
		"get app via alice's org": func() error {
			_, err := bc.GetApp(ctx, req(&customerv1.GetAppRequest{OrganizationId: orgA, AppId: appA}))
			return err
		},
		"list releases": func() error {
			_, err := bc.ListReleases(ctx, req(&customerv1.ListReleasesRequest{OrganizationId: orgB, AppId: appA}))
			return err
		},
		"list runtimes": func() error {
			_, err := bc.ListRuntimes(ctx, req(&customerv1.ListRuntimesRequest{OrganizationId: orgB, AppId: appA}))
			return err
		},
		"list alice's apps": func() error {
			_, err := bc.ListApps(ctx, req(&customerv1.ListAppsRequest{OrganizationId: orgA}))
			return err
		},
	} {
		wantCode(t, name, call(), connect.CodeNotFound)
	}
}

// The database itself refuses a release that names another app's, platform's
// or organization's runtime, even for a caller that skips the service.
func TestReleasesCanOnlyUseTheirOwnRuntime(t *testing.T) {
	srv := customerServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "FK").GetId()
	app1 := newApp(t, srv, owner, org, slugFor("one")).GetId()
	app2 := newApp(t, srv, owner, org, slugFor("two")).GetId()
	token := mintToken(t, srv, owner, org, "releases:write")
	_, res := rest(t, srv, "POST", "/v1/apps/"+app1+"/releases", token, release("android", "1.0.0", "1", inputs(fingerprint.Android)))
	runtime1 := res["release"].(map[string]any)["runtimeId"].(string)

	ctx := context.Background()
	insert := func(app, platform string) error {
		return db.InTenantTx(ctx, pool(t, customerURL), uuid.MustParse(org), func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO releases (org_id, app_id, platform, runtime_id, version, build, created_by_type, created_by)
				VALUES ($1, $2, $3, $4, '9.9.9', '99', 'identity', $5)`, org, app, platform, runtime1, owner.ID)
			return err
		})
	}
	if err := insert(app2, "android"); sqlState(err) != "23503" {
		t.Errorf("another app's runtime: err = %v, want foreign key violation", err)
	}
	if err := insert(app1, "ios"); sqlState(err) != "23503" {
		t.Errorf("another platform's runtime: err = %v, want foreign key violation", err)
	}
	for _, stmt := range []string{"UPDATE runtimes SET fingerprint = fingerprint", "DELETE FROM runtimes", "UPDATE releases SET version = version", "DELETE FROM releases", "UPDATE apps SET slug = slug", "DELETE FROM apps"} {
		if err := execInTenant(pool(t, customerURL), uuid.MustParse(org), stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("%q: err = %v, want permission denied (runtimes and releases are append-only)", stmt, err)
		}
	}
}
