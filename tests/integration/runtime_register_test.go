//go:build integration

package integration

import (
	"testing"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
)

// A build registers its runtime before the store build exists (ADR-0016 §3); the
// later release finds the same runtime, and the usual scope and tenant rules apply.
func TestRuntimeRegisteredAtBuildTimeIsReusedByTheRelease(t *testing.T) {
	srv := customerServer(t)
	owner, other := newCustomer(t, "owner"), newCustomer(t, "other")
	org := newOrgFor(t, orgClient(srv, owner), "Build time").GetId()
	app := newApp(t, srv, owner, org, slugFor("embed"))
	token := mintToken(t, srv, owner, org, "apps:read", "releases:write")
	path := "/v1/apps/" + app.GetId() + "/runtimes"
	android := inputs(fingerprint.Android)

	code, first := rest(t, srv, "POST", path, token, android)
	if code != 201 || first["newRuntime"] != true {
		t.Fatalf("first registration = %d %v, want 201 and a new runtime", code, first)
	}
	rt := first["runtime"].(map[string]any)
	if rt["fingerprint"] != fingerprint.Of(android) {
		t.Fatalf("fingerprint = %v; must be the server's own computation", rt["fingerprint"])
	}
	code, again := rest(t, srv, "POST", path, token, android)
	if code != 200 || again["newRuntime"] != false || again["runtime"].(map[string]any)["id"] != rt["id"] {
		t.Fatalf("second registration = %d %v, want 200 and the same runtime", code, again)
	}
	code, rel := rest(t, srv, "POST", "/v1/apps/"+app.GetId()+"/releases", token, release("android", "1.0.0", "1", android))
	if code != 201 || rel["newRuntime"] != false || rel["release"].(map[string]any)["runtimeId"] != rt["id"] {
		t.Fatalf("release = %d %v, want it to reuse runtime %v", code, rel, rt["id"])
	}

	readOnly := mintToken(t, srv, owner, org, "apps:read")
	if code, body := rest(t, srv, "POST", path, readOnly, android); code != 403 {
		t.Fatalf("token without releases:write = %d %v, want 403", code, body)
	}
	jsc := inputs(fingerprint.Android, func(in *fingerprint.Inputs) { in.Engine = "jsc" })
	if code, body := rest(t, srv, "POST", path, token, jsc); code != 400 {
		t.Fatalf("JSC runtime = %d %v, want 400", code, body)
	}
	otherOrg := newOrgFor(t, orgClient(srv, other), "Other").GetId()
	otherToken := mintToken(t, srv, other, otherOrg, "apps:read", "releases:write")
	if code, body := rest(t, srv, "POST", path, otherToken, android); code != 404 {
		t.Fatalf("another tenant's app = %d %v, want 404", code, body)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'runtime.register' AND outcome = 'success'"); n != 1 {
		t.Fatalf("runtime.register audit events = %d, want 1", n)
	}
}
