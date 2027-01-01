//go:build integration

package integration

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/nativelines"
)

// TestIOSCrashSymbols covers B2 on the server (ADR-0054): an iOS crash record
// as the Swift core builds it from MetricKit (native frames with images, a
// thread) is accepted, and a dSYM line table uploaded for iOS names its frame.
func TestIOSCrashSymbols(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "iOS").GetId()
	app := newApp(t, srv, owner, org, slugFor("ios")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "symbols:write")
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}

	// A real Mach-O with an LC_UUID and DWARF, as a dSYM's DWARF file is.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {\n\tprintln(\"crash\")\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", "Shop", ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	bin, err := os.ReadFile(filepath.Join(dir, "Shop"))
	if err != nil {
		t.Fatal(err)
	}
	tabs, err := nativelines.FromMachO(bytes.NewReader(bin))
	if err != nil || len(tabs) != 1 {
		t.Fatalf("tables = %v, %v", tabs, err)
	}
	tab := tabs[0]
	lines, err := tab.Encode()
	if err != nil {
		t.Fatal(err)
	}
	code, up := rest(t, srv, "POST", "/v1/apps/"+app+"/symbols", token, map[string]any{"kind": "native_lines", "platform": "ios",
		"debugId": tab.BuildID, "mapSha256": sha256Hex(lines), "sizeBytes": len(lines)})
	if code != 200 {
		t.Fatalf("create = %d %v", code, up)
	}
	if code := put(t, up["upload"].(map[string]any), lines); code != 200 {
		t.Fatalf("PUT = %d", code)
	}
	path := "/v1/apps/" + app + "/symbols/" + tab.BuildID
	if code, f := rest(t, srv, "POST", path+"/complete?kind=native_lines", token, nil); code != 200 {
		t.Fatalf("complete = %d %v", code, f)
	}
	for i := 0; ; i++ {
		if _, f := rest(t, srv, "GET", path+"?kind=native_lines", token, nil); f["status"] == "ready" {
			break
		} else if i == 100 {
			t.Fatalf("the line table never got ready: %v", f)
		}
		time.Sleep(100 * time.Millisecond)
	}
	var main nativelines.Function
	for _, f := range tab.Functions {
		if f.Name == "main.main" {
			main = f
		}
	}

	installation := "install-" + uuid.NewString()[:8]
	cfg := monitorConfig(org, app, installation, "4.2.0", "")
	cfg["platform"] = "ios"
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", cfg)
	tok := ans["token"].(string)
	const base = 0x104000000
	crash := monitorRecord(t, "error", map[string]any{"handled": false, "mechanism": "osCrash",
		"exceptions": []any{map[string]any{"type": "SIGSEGV", "message": "Namespace SIGNAL, Code 11", "language": "native", "frames": []any{
			map[string]any{"address": fmt.Sprintf("0x%x", base+main.Start+4), "image": 0, "inApp": true}}}},
		"threads": []any{map[string]any{"name": "Thread 1", "language": "native", "frames": []any{map[string]any{"address": "0x1a2b3c", "inApp": false}}}},
		"images":  []any{map[string]any{"id": tab.BuildID, "name": "Shop", "base": fmt.Sprintf("0x%x", base)}}})
	b := monitorBatch(t, org, app, installation, tok, newV7(t), crash)
	b["platform"] = "ios"
	if c, a, _ := postMonitor(t, in, "/v1/monitor/records", b); c != 202 || a["accepted"] != float64(1) {
		t.Fatalf("records = %d %v", c, a)
	}
	drain(t)
	list, err := mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(list.Msg.GetData().GetIssues()) != 1 {
		t.Fatalf("issues = %v, %v", list, err)
	}
	ev, err := mon.ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: list.Msg.GetData().GetIssues()[0].GetNumber()}))
	if err != nil {
		t.Fatal(err)
	}
	f := ev.Msg.GetData().GetEvents()[0].GetExceptions()[0].GetFrames()[0]
	if f.GetFunction() != "main.main" || !strings.HasSuffix(f.GetFile(), "main.go") || f.GetLine() == 0 {
		t.Fatalf("the iOS frame = %v", f)
	}
}
