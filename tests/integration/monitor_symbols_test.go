//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// Two composed Hermes maps as the CLI uploads them, for two bundles: column
// 101 of line 1 is crash() in App.tsx line 10 in the store build, and
// otherFn() in Update.tsx line 5 in the update.
const (
	storeMap = `{"version":3,"sources":["/Users/jane/shop/App.tsx","/Users/jane/shop/node_modules/react/index.js"],"names":["crash","render"],` +
		`"mappings":"AAAA,oGASIA,oGCPFC","sourcesContent":["l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nthrow new RangeError('boom')\nl11",null]}`
	updateMap = `{"version":3,"sources":["/Users/jane/shop/Update.tsx"],"names":["otherFn"],"mappings":"AAAA,oGAIAA"}`
)

// TestMonitorSymbols covers phase A3 (ADR-0036 §18, §19): source map upload
// with symbols:write and first-write-wins, the worker's parsing and
// rejection, frames read with the map of the bundle the session ran (an
// update's map, not the store build's), the hold for a missing map and the
// missing-file state, and source lines only for monitoring.sensitive.
func TestMonitorSymbols(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	startWorker(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Symbols").GetId()
	app := newApp(t, srv, owner, org, slugFor("sym")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	token := mintToken(t, srv, owner, org, "apps:read", "symbols:write")
	readOnly := mintToken(t, srv, owner, org, "apps:read")
	stranger := newCustomer(t, "stranger")
	otherOrg := newOrgFor(t, orgClient(srv, stranger), "Elsewhere").GetId()
	strangerToken := mintToken(t, srv, stranger, otherOrg, "apps:read", "symbols:write")

	storeBundle, updateBundle, newBundle := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	create := func(tok, bundle string, m []byte) (int, map[string]any) {
		return rest(t, srv, "POST", "/v1/apps/"+app+"/symbols", tok, map[string]any{"kind": "js_source_map", "platform": "android",
			"bundleSha256": bundle, "mapSha256": sha256Hex(m), "sizeBytes": len(m), "appVersion": "4.2.0"})
	}
	ship := func(bundle string, m []byte) map[string]any {
		t.Helper()
		code, up := create(token, bundle, m)
		if code != 200 {
			t.Fatalf("create = %d %v", code, up)
		}
		if code := put(t, up["upload"].(map[string]any), m); code != 200 {
			t.Fatalf("PUT = %d", code)
		}
		if code, f := rest(t, srv, "POST", "/v1/apps/"+app+"/symbols/"+bundle+"/complete", token, nil); code != 200 {
			t.Fatalf("complete = %d %v", code, f)
		}
		for range 100 {
			if _, f := rest(t, srv, "GET", "/v1/apps/"+app+"/symbols/"+bundle, token, nil); f["status"] != "processing" {
				return f
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("the worker never finished the map")
		return nil
	}

	if code, _ := create(readOnly, storeBundle, []byte(storeMap)); code != 403 {
		t.Fatalf("upload without symbols:write = %d, want 403", code)
	}
	if f := ship(storeBundle, []byte(storeMap)); f["status"] != "ready" || f["appVersion"] != "4.2.0" {
		t.Fatalf("store map = %v", f)
	}
	if code, _ := create(token, storeBundle, []byte(updateMap)); code != 409 {
		t.Fatalf("a second map for the same bundle = %d, want 409 (first write wins)", code)
	}
	if code, _ := rest(t, srv, "GET", "/v1/apps/"+app+"/symbols/"+storeBundle, strangerToken, nil); code != 404 {
		t.Fatalf("another organization reading the map = %d, want 404", code)
	}
	if f := ship(updateBundle, []byte(updateMap)); f["status"] != "ready" {
		t.Fatalf("update map = %v", f)
	}
	bad := []byte(`{"version":3,"sources":["a.js"],"names":[],"mappings":"A!"}`)
	if f := ship(strings.Repeat("d", 64), bad); f["status"] != "rejected" || !strings.Contains(f["rejectReason"].(string), "base64") {
		t.Fatalf("a broken map = %v", f)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'symbols.upload' AND outcome = 'success'"); n != 3 {
		t.Fatalf("%d upload audit events, want 3", n)
	}

	// Errors from three sessions: the store build, the update it rolled
	// forward to, and a brand-new bundle with no map yet.
	if _, err := monitoringClient(srv, owner).SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok, _ := ans["token"].(string)
	crash := func(bundle, typ string) {
		t.Helper()
		session := newV7(t)
		e := map[string]any{"handled": false, "mechanism": "jsGlobal",
			"exceptions": []any{map[string]any{"type": typ, "message": "boom", "language": "javascript",
				"frames": []any{map[string]any{"file": "index.android.bundle", "line": 1, "column": 151, "inApp": true}}}}}
		b := monitorBatch(t, org, app, installation, tok, session, monitorRecord(t, "error", e), monitorRecord(t, "session", map[string]any{"status": "started"}))
		code := b["sessions"].([]any)[0].(map[string]any)["code"].(map[string]any)
		if bundle != "" {
			code["bundleDigest"] = bundle
		}
		if c, ans, _ := postMonitor(t, in, "/v1/monitor/records", b); c != 202 || ans["accepted"] != float64(2) {
			t.Fatalf("records = %d %v", c, ans)
		}
	}
	crash(storeBundle, "StoreError")
	crash(updateBundle, "UpdateError")
	crash(newBundle, "NewError")
	crash("", "NoDigestError")
	drain(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_error_inbox WHERE held_until > now()"); n != 1 {
		t.Fatalf("%d errors held for a missing map, want 1", n)
	}
	// Ten minutes pass without the new bundle's map: it is grouped and says which file is missing.
	ownerExec(t, org, "UPDATE app_error_inbox SET received_at = received_at - interval '11 minutes', held_until = now() - interval '1 minute' WHERE app_id = $1", app)
	drain(t)

	event := func(p person, typ string, sensitive bool) (*customerv1.IssueEvent, error) {
		t.Helper()
		list, err := monitoringClient(srv, p).ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range list.Msg.GetData().GetIssues() {
			if i.GetType() == typ {
				r, err := monitoringClient(srv, p).ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: i.GetNumber(), IncludeSensitive: sensitive}))
				if err != nil {
					return nil, err
				}
				return r.Msg.GetData().GetEvents()[0], nil
			}
		}
		t.Fatalf("no %s issue in %v", typ, list.Msg.GetData().GetIssues())
		return nil, nil
	}
	ev, err := event(owner, "StoreError", true)
	f := ev.GetExceptions()[0].GetFrames()[0]
	if err != nil || ev.GetSymbolication() != "ok" || f.GetFunction() != "crash" || f.GetFile() != "App.tsx" || f.GetLine() != 10 ||
		f.GetContext().GetLine() != "throw new RangeError('boom')" || len(f.GetContext().GetPre()) != 3 {
		t.Fatalf("store build event = %v, %v", ev, err)
	}
	if ev, _ := event(owner, "UpdateError", false); ev.GetExceptions()[0].GetFrames()[0].GetFunction() != "otherFn" ||
		ev.GetExceptions()[0].GetFrames()[0].GetFile() != "Update.tsx" || ev.GetBundleSha256() != updateBundle {
		t.Fatalf("the update's error was read with the wrong map: %v", ev)
	}
	ev, err = event(viewer, "StoreError", false)
	if err != nil || ev.GetExceptions()[0].GetFrames()[0].GetContext() != nil || ev.GetExceptions()[0].GetFrames()[0].GetFunction() != "crash" {
		t.Fatalf("a viewer's event = %v, %v (source lines are sensitive)", ev, err)
	}
	_, err = event(viewer, "StoreError", true)
	wantCode(t, "a viewer asking for source lines", err, connect.CodePermissionDenied)
	if ev, _ := event(owner, "NewError", false); ev.GetSymbolication() != "missing" || ev.GetBundleSha256() != newBundle ||
		ev.GetExceptions()[0].GetFrames()[0].GetFile() != "index.android.bundle" {
		t.Fatalf("missing-map event = %v", ev)
	}
	if ev, _ := event(owner, "NoDigestError", false); ev.GetSymbolication() != "no_digest" {
		t.Fatalf("no-digest event = %v", ev)
	}

	// The console lists the maps and the Setup checklist knows the newest bundle's map.
	files, err := monitoringClient(srv, viewer).ListSymbolFiles(ctx, req(&customerv1.ListSymbolFilesRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(files.Msg.GetData().GetFiles()) != 3 {
		t.Fatalf("symbol files = %v, %v", files, err)
	}
	setup, err := monitoringClient(srv, viewer).GetMonitoringSetup(ctx, req(&customerv1.GetMonitoringSetupRequest{OrganizationId: org, AppId: app}))
	if err != nil || setup.Msg.GetData().GetNewestBundleSha256() == "" {
		t.Fatalf("setup = %v, %v", setup, err)
	}

	// A device can't send what only the worker writes.
	session := newV7(t)
	forged := monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured", "symbolication": map[string]any{"status": "ok"},
		"exceptions": []any{map[string]any{"type": "E", "language": "javascript", "frames": []any{map[string]any{"file": "a.js", "context": map[string]any{"line": "x"}}}}}})
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, session, forged))
	wantCounts(t, ans, 0, 0, 1, 0, "on")
}
