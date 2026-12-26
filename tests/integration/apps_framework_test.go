//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// An app records its framework (ADR-0030). Only React Native apps get
// releases, runtimes and updates; every framework gets Data. Owners and admins
// change the framework (audited) until the app has code.
func TestAppFrameworkGatesCodeUpdates(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, admin, dev, other := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "dev"), newCustomer(t, "other")
	org := newOrgFor(t, orgClient(srv, owner), "Frameworks").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	token := mintToken(t, srv, owner, org, "apps:read", "releases:write", "updates:write")

	rn := newApp(t, srv, owner, org, slugFor("rn"))
	if rn.GetFramework() != customerv1.Framework_FRAMEWORK_REACT_NATIVE {
		t.Fatalf("default framework = %v, want react native", rn.GetFramework())
	}
	created, err := appClient(srv, owner).CreateApp(ctx, req(&customerv1.CreateAppRequest{
		OrganizationId: org, Name: "Flutter shop", Slug: slugFor("flutter"), Framework: customerv1.Framework_FRAMEWORK_FLUTTER,
		Platforms: []*customerv1.AppPlatform{{Platform: customerv1.Platform_PLATFORM_ANDROID, StoreId: "com.example.fluttershop"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	flutter := created.Msg.GetData().GetApp()
	if flutter.GetFramework() != customerv1.Framework_FRAMEWORK_FLUTTER {
		t.Fatalf("created framework = %v, want flutter", flutter.GetFramework())
	}
	if code, a := rest(t, srv, "GET", "/v1/apps/"+flutter.GetId(), token, nil); code != 200 || a["framework"] != "flutter" {
		t.Fatalf("REST app = %d %v, want framework flutter", code, a)
	}

	android := inputs(fingerprint.Android)
	base := "/v1/apps/" + flutter.GetId()
	for what, call := range map[string]func() (int, map[string]any){
		"runtime": func() (int, map[string]any) { return rest(t, srv, "POST", base+"/runtimes", token, android) },
		"release": func() (int, map[string]any) {
			return rest(t, srv, "POST", base+"/releases", token, release("android", "1.0.0", "1", android))
		},
		"update": func() (int, map[string]any) {
			return rest(t, srv, "POST", base+"/updates", token, map[string]any{
				"platform": "android", "runtimeId": uuid.NewString(), "format": "rn-hermes-bundle-v1",
				"files": []map[string]any{{"path": "index.android.bundle", "artifactId": uuid.NewString()}},
			})
		},
	} {
		code, body := call()
		if code != 409 || body["code"] != "react_native_only" || !strings.Contains(body["detail"].(string), "Data") {
			t.Errorf("%s on a Flutter app = %d %v, want 409 react_native_only pointing to Data", what, code, body)
		}
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM runtimes WHERE app_id = $1", flutter.GetId()); n != 0 {
		t.Fatalf("runtimes on the Flutter app = %d, want 0", n)
	}

	set := func(p person, app string, f customerv1.Framework) (*customerv1.App, error) {
		res, err := appClient(srv, p).SetAppFramework(ctx, req(&customerv1.SetAppFrameworkRequest{OrganizationId: org, AppId: app, Framework: f}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData().GetApp(), nil
	}
	_, err = set(dev, flutter.GetId(), customerv1.Framework_FRAMEWORK_NATIVE)
	wantCode(t, "developer changing the framework", err, connect.CodePermissionDenied)
	_, err = set(other, flutter.GetId(), customerv1.Framework_FRAMEWORK_NATIVE)
	wantCode(t, "another tenant changing the framework", err, connect.CodeNotFound)
	_, err = set(owner, flutter.GetId(), customerv1.Framework_FRAMEWORK_UNSPECIFIED)
	wantCode(t, "unspecified framework", err, connect.CodeInvalidArgument)
	if a, err := set(admin, flutter.GetId(), customerv1.Framework_FRAMEWORK_KOTLIN_MULTIPLATFORM); err != nil || a.GetFramework() != customerv1.Framework_FRAMEWORK_KOTLIN_MULTIPLATFORM {
		t.Fatalf("admin changing the framework = %v %v, want kotlin multiplatform", a, err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'app.framework' AND outcome = 'success' AND target_id = $1", flutter.GetId()); n != 1 {
		t.Fatalf("app.framework audit events = %d, want 1", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'app.framework' AND outcome = 'denied'"); n != 1 {
		t.Fatalf("denied app.framework audit events = %d, want 1", n)
	}

	if code, body := rest(t, srv, "POST", "/v1/apps/"+rn.GetId()+"/runtimes", token, android); code != 201 {
		t.Fatalf("runtime on the React Native app = %d %v", code, body)
	}
	_, err = set(owner, rn.GetId(), customerv1.Framework_FRAMEWORK_FLUTTER)
	wantCode(t, "leaving React Native with a runtime", err, connect.CodeFailedPrecondition)
	if err != nil && !strings.Contains(err.Error(), "stays React Native") {
		t.Errorf("precondition message = %q", err)
	}
	if a, err := set(owner, rn.GetId(), customerv1.Framework_FRAMEWORK_REACT_NATIVE); err != nil || a.GetFramework() != customerv1.Framework_FRAMEWORK_REACT_NATIVE {
		t.Fatalf("keeping React Native = %v %v", a, err)
	}
}

// Data works for every framework: a Flutter app drafts and signs a revision.
func TestDataWorksOnAFlutterApp(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Flutter data").GetId()
	s := dataApp(t, srv, owner, org, newTrust(t))
	if _, err := appClient(srv, owner).SetAppFramework(ctx, req(&customerv1.SetAppFrameworkRequest{
		OrganizationId: org, AppId: s.app, Framework: customerv1.Framework_FRAMEWORK_FLUTTER,
	})); err != nil {
		t.Fatal(err)
	}
	if code, b := createSchema(t, srv, s, "promo", 1, homeKeys); code != 201 {
		t.Fatalf("schema on a Flutter app = %d %v", code, b)
	}
	signedData(t, srv, s, `{"banner.text":"Hi"}`, nil)
}
