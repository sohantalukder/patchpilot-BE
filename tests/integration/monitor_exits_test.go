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
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/nativelines"
)

// exitMapping maps a.a.onCreate line 3 to MainActivity.onCreate line 22 for app build 412.
const exitMapping = `# compiler: R8
com.example.shop.MainActivity -> a.a:
# {"id":"sourceFile","fileName":"MainActivity.kt"}
    1:4:void onCreate(android.os.Bundle):20:23 -> onCreate
`

// nativeTestLib builds a small linux/arm64 ELF with a GNU build ID and DWARF
// lines, standing in for an app's unstripped .so.
func nativeTestLib(t *testing.T) nativelines.Table {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {\n\tprintln(\"crash\")\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-ldflags=-B=0xb1b1b1b1c0ffee01", "-o", "libshop.so", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "libshop.so"))
	if err != nil {
		t.Fatal(err)
	}
	tab, err := nativelines.FromELF(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return tab
}

func pbStr(n protowire.Number, s string) []byte {
	return protowire.AppendString(protowire.AppendTag(nil, n, protowire.BytesType), s)
}

func pbMsg(n protowire.Number, parts ...[]byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(nil, n, protowire.BytesType), bytes.Join(parts, nil))
}

func pbNum(n protowire.Number, v uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(nil, n, protowire.VarintType), v)
}

// testTombstone is a SIGSEGV in thread 7 at rel in libshop.so, loaded at base.
func testTombstone(buildID string, rel, base uint64) []byte {
	frame := pbMsg(4, pbNum(1, rel), pbNum(2, base+rel), pbStr(6, "/data/app/~~x==/com.example.shop/lib/arm64/libshop.so"), pbStr(8, buildID))
	thread := pbMsg(2, pbNum(1, 7), pbStr(2, "RenderThread"), pbMsg(3, pbStr(1, "x0"), pbNum(2, 0x41414141)), frame)
	return bytes.Join([][]byte{pbNum(6, 7),
		pbMsg(10, pbNum(1, 11), pbStr(2, "SIGSEGV"), pbStr(4, "SEGV_MAPERR"), pbNum(8, 1), pbNum(9, 0)),
		pbMsg(16, pbNum(1, 7), thread)}, nil)
}

const testANR = `----- pid 4242 at 2027-01-01 10:00:00.000 -----
DALVIK THREADS (2):
"main" prio=5 tid=1 Sleeping
  at java.lang.Thread.sleep(Native method)
  at a.a.onCreate(SourceFile:3)

"OkHttp Dispatcher" prio=5 tid=12 Waiting
  at java.lang.Object.wait(Native method)
----- end 4242 -----
`

// TestMonitorExits covers phase B1 on the server (ADR-0036 §8, §19;
// monitor-v1 "Exit records", "Symbol files"): report slots only for verified
// exit records of the right mechanism, report uploads whatever the capture
// options say, the worker holding an error for its report, parsing an ANR
// trace and a tombstone into threads, R8 retracing by app build and native
// frames read with a line table, reports deleted after grouping, and a
// report that never came.
func TestMonitorExits(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Exits").GetId()
	app := newApp(t, srv, owner, org, slugFor("exit")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "symbols:write")
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}

	ship := func(kind, debugID string, data []byte) map[string]any {
		t.Helper()
		code, up := rest(t, srv, "POST", "/v1/apps/"+app+"/symbols", token, map[string]any{"kind": kind, "platform": "android",
			"debugId": debugID, "mapSha256": sha256Hex(data), "sizeBytes": len(data)})
		if code != 200 {
			t.Fatalf("create %s = %d %v", kind, code, up)
		}
		if code := put(t, up["upload"].(map[string]any), data); code != 200 {
			t.Fatalf("PUT = %d", code)
		}
		path := "/v1/apps/" + app + "/symbols/" + debugID
		if code, f := rest(t, srv, "POST", path+"/complete?kind="+kind, token, nil); code != 200 {
			t.Fatalf("complete = %d %v", code, f)
		}
		for range 100 {
			if _, f := rest(t, srv, "GET", path+"?kind="+kind, token, nil); f["status"] != "processing" {
				return f
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("the worker never finished the file")
		return nil
	}
	if f := ship("r8_mapping", "412", []byte(exitMapping)); f["status"] != "ready" || f["debugId"] != "412" || f["bundleSha256"] != nil {
		t.Fatalf("R8 mapping = %v", f)
	}
	lib := nativeTestLib(t)
	lines, err := lib.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if f := ship("native_lines", lib.BuildID, lines); f["status"] != "ready" {
		t.Fatalf("line table = %v", f)
	}
	if f := ship("native_lines", "0011223344556677", lines); f["status"] != "rejected" || !strings.Contains(f["rejectReason"].(string), lib.BuildID) {
		t.Fatalf("a line table under another build ID = %v", f)
	}
	if f := ship("dart_obfuscation", lib.BuildID, []byte(`["CheckoutError","ab"]`)); f["status"] != "ready" {
		t.Fatalf("Dart obfuscation map = %v", f)
	}
	if f := ship("dart_obfuscation", "0011223344556677", []byte(`["odd"]`)); f["status"] != "rejected" {
		t.Fatalf("a broken Dart obfuscation map = %v", f)
	}
	if code, f := rest(t, srv, "POST", "/v1/apps/"+app+"/symbols", token, map[string]any{"kind": "r8_mapping", "platform": "android",
		"debugId": "1.2", "mapSha256": sha256Hex(lines), "sizeBytes": 10}); code != 400 {
		t.Fatalf("an R8 mapping for a non-numeric build = %d %v", code, f)
	}

	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	exit := func(tok, typ, lang, mechanism, kind string) (string, map[string]any) {
		t.Helper()
		id := newV7(t)
		e := map[string]any{"handled": false, "mechanism": mechanism,
			"exceptions": []any{map[string]any{"type": typ, "message": "from the exit", "language": lang, "frames": []any{}}},
			"report":     map[string]any{"id": id, "kind": kind}}
		_, ans, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), monitorRecord(t, "error", e)))
		return id, ans
	}
	var main nativelines.Function
	for _, f := range lib.Functions {
		if f.Name == "main.main" {
			main = f
		}
	}
	obfuscated := monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured",
		"exceptions": []any{map[string]any{"type": "ab", "message": "declined", "language": "dart", "frames": []any{}}},
		"rawTrace":   fmt.Sprintf("build_id: '%s'\n    #00 abs 0000007a00001000 virt %016x _kDartIsolateSnapshotInstructions+0x10\n", lib.BuildID, main.Start+4)})
	postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), obfuscated))
	native, ans := exit(tok, "NativeCrash", "native", "osCrash", "tombstone")
	wantCounts(t, ans, 1, 0, 0, 0, "on")
	anr, _ := exit(tok, "ApplicationNotResponding", "jvm", "osAnr", "anr")
	exit(tok, "LostReport", "jvm", "osAnr", "anr")
	_, ans = exit(tok, "Wrong", "jvm", "osAnr", "tombstone")
	wantCounts(t, ans, 0, 0, 1, 0, "on")
	_, ans = exit(tok, "Wrong", "jvm", "captured", "anr")
	wantCounts(t, ans, 0, 0, 1, 0, "on")
	unverified, _ := exit("", "Unverified", "jvm", "osAnr", "anr")
	if n := countInOrg(t, org, "SELECT count(*) FROM app_attachments WHERE app_id = $1 AND kind IN ('anr', 'tombstone')", app); n != 3 {
		t.Fatalf("%d report slots, want 3 (verified exit records only)", n)
	}
	const base = 0x7a00000000
	for name, c := range map[string]struct {
		id, ct string
		body   []byte
		want   int
	}{
		"a tombstone sent as an ANR":  {native, monitor.ANRType, []byte(testANR), 404},
		"a JPEG with screenshots off": {anr, "image/jpeg", testScreenshotJPEG(t, 10, 10), 409},
		"an unverified record's slot": {unverified, monitor.ANRType, []byte(testANR), 404},
		"empty":                       {anr, monitor.ANRType, nil, 400},
		"over 2 MiB":                  {anr, monitor.ANRType, make([]byte, monitor.MaxReportBody+1), 413},
	} {
		if got := uploadAttachment(t, in, c.id, tok, c.ct, c.body); got != c.want {
			t.Errorf("%s: upload = %d, want %d", name, got, c.want)
		}
	}
	// Captures stay off: reports don't need them.
	if got := uploadAttachment(t, in, native, tok, monitor.TombstoneType, testTombstone(lib.BuildID, main.Start+4, base)); got != 202 {
		t.Fatalf("tombstone upload = %d", got)
	}
	drain(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_error_inbox WHERE app_id = $1 AND held_until > now()", app); n != 2 {
		t.Fatalf("%d errors waiting for their reports, want 2 (the ANR and the lost one; the unverified record lost its report at intake)", n)
	}
	if got := uploadAttachment(t, in, anr, tok, monitor.ANRType, []byte(testANR)); got != 202 {
		t.Fatalf("ANR upload = %d", got)
	}
	ownerExec(t, org, "UPDATE app_error_inbox SET held_until = now() - interval '1 second' WHERE app_id = $1", app)
	drain(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_error_inbox WHERE app_id = $1", app); n != 1 {
		t.Fatalf("%d errors left in the inbox, want 1 (the lost report still due)", n)
	}
	ownerExec(t, org, "UPDATE app_error_inbox SET received_at = received_at - interval '11 minutes', held_until = now() - interval '1 second' WHERE app_id = $1", app)
	drain(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_attachments WHERE app_id = $1", app); n != 0 {
		t.Fatalf("%d report rows after grouping, want 0 (reports are never kept)", n)
	}

	event := func(typ string) *customerv1.IssueEvent {
		t.Helper()
		list, err := mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range list.Msg.GetData().GetIssues() {
			if i.GetType() == typ {
				r, err := mon.ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: i.GetNumber()}))
				if err != nil {
					t.Fatal(err)
				}
				return r.Msg.GetData().GetEvents()[0]
			}
		}
		t.Fatalf("no %s issue", typ)
		return nil
	}
	ev := event("SIGSEGV")
	x := ev.GetExceptions()[0]
	f := x.GetFrames()[0]
	if x.GetMessage() != "SEGV_MAPERR, fault address 0x0" || f.GetFunction() != "main.main" || !strings.HasSuffix(f.GetFile(), "main.go") ||
		f.GetLine() == 0 || !f.GetInApp() || f.GetAddress() != fmt.Sprintf("0x%x", base+main.Start+4) {
		t.Fatalf("native crash event = %v", ev)
	}
	if len(ev.GetThreads()) != 1 || !ev.GetThreads()[0].GetFailing() || ev.GetThreads()[0].GetName() != "RenderThread" {
		t.Fatalf("native crash threads = %v", ev.GetThreads())
	}
	ev = event("ApplicationNotResponding")
	frames := ev.GetExceptions()[0].GetFrames()
	if len(frames) != 2 || frames[1].GetModule() != "com.example.shop.MainActivity" || frames[1].GetFunction() != "onCreate" ||
		frames[1].GetFile() != "MainActivity.kt" || frames[1].GetLine() != 22 || !frames[1].GetInApp() {
		t.Fatalf("ANR frames = %v", frames)
	}
	if len(ev.GetThreads()) != 2 || ev.GetThreads()[1].GetName() != "OkHttp Dispatcher" {
		t.Fatalf("ANR threads = %v", ev.GetThreads())
	}
	if ev := event("LostReport"); len(ev.GetExceptions()[0].GetFrames()) != 0 || len(ev.GetThreads()) != 0 {
		t.Fatalf("an error whose report never came = %v", ev)
	}
	files, err := mon.ListSymbolFiles(ctx, req(&customerv1.ListSymbolFilesRequest{OrganizationId: org, AppId: app}))
	if ev := event("CheckoutError"); ev.GetExceptions()[0].GetFrames()[0].GetFunction() != "main.main" {
		t.Fatalf("the deobfuscated Dart error = %v", ev)
	}
	if err != nil || len(files.Msg.GetData().GetFiles()) != 5 {
		t.Fatalf("symbol files = %v, %v", files, err)
	}
}
