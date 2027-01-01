package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/nativelines"
)

const testMap = `{"version":3,"sources":["App.tsx"],"names":[],"mappings":"AAAA"}`

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func symbolFileJSON(bundleSum, mapSum, status, extra string) string {
	return `{"bundleSha256":"` + bundleSum + `","kind":"js_source_map","platform":"android","mapSha256":"` + mapSum +
		`","sizeBytes":` + strconv.Itoa(len(testMap)) + `,"status":"` + status + `"` + extra + `,"createTime":"2027-01-01T00:00:00Z"}`
}

// symbolsEnv is a logged-in project with a bundle and a map on disk.
func symbolsEnv(t *testing.T, routes map[string]stubReply, mapBody string) (*stubAPI, testEnv, string, string) {
	t.Helper()
	api := newStubAPI(t, routes)
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
	return api, e, writeTemp(t, "index.android.bundle", []byte("hbc")), writeTemp(t, "index.android.bundle.map", []byte(mapBody))
}

func TestSymbolsUploadPutsWithTheSignedHeadersCompletesAndPolls(t *testing.T) {
	base := "/v1/apps/" + appID + "/symbols"
	bundleSum, mapSum := sha("hbc"), sha(testMap)
	api, e, bundle, mapFile := symbolsEnv(t, map[string]stubReply{}, testMap)
	api.routes["POST "+base] = stubReply{200, `{"symbolFile":` + symbolFileJSON(bundleSum, mapSum, "awaiting_upload", "") +
		`,"upload":{"method":"PUT","url":"` + api.URL + `/upload","expireTime":"2027-01-01T00:15:00Z","headers":{"Content-Length":"` +
		strconv.Itoa(len(testMap)) + `","X-Amz-Meta-Test":"signed"}}}`}
	api.routes["PUT /upload"] = stubReply{200, ""}
	api.routes["POST "+base+"/"+bundleSum+"/complete"] = stubReply{200, symbolFileJSON(bundleSum, mapSum, "processing", "")}
	api.routes["GET "+base+"/"+bundleSum] = stubReply{200, symbolFileJSON(bundleSum, mapSum, "ready", "")}

	if code := run(t, e, "symbols", "upload", "--platform", "android", "--bundle", bundle, "--map", mapFile, "--app-version", "1.4.0"); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	var paths []string
	for _, r := range api.requests {
		paths = append(paths, r.Method+" "+r.Path)
	}
	if want := []string{"POST " + base, "PUT /upload", "POST " + base + "/" + bundleSum + "/complete", "GET " + base + "/" + bundleSum}; strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("requests = %v", paths)
	}
	create, upload := api.requests[0], api.requests[1]
	if create.Body["bundleSha256"] != bundleSum || create.Body["mapSha256"] != mapSum || create.Body["kind"] != "js_source_map" ||
		create.Body["platform"] != "android" || create.Body["appVersion"] != "1.4.0" || create.Body["sizeBytes"] != float64(len(testMap)) {
		t.Fatalf("create body = %v", create.Body)
	}
	if upload.Raw != testMap || upload.Header.Get("Content-Length") != strconv.Itoa(len(testMap)) || upload.Header.Get("X-Amz-Meta-Test") != "signed" {
		t.Fatalf("upload = %q, headers %v", upload.Raw, upload.Header)
	}
	if !strings.Contains(e.out.String(), "ready") {
		t.Fatalf("output = %s", e.out)
	}
}

func TestSymbolsUploadConflictKeepsTheFirstMap(t *testing.T) {
	base := "/v1/apps/" + appID + "/symbols"
	bundleSum := sha("hbc")
	conflict := stubReply{409, `{"type":"about:blank","title":"Conflict","status":409,"code":"already_exists"}`}
	for name, tc := range map[string]struct {
		mapSum string
		code   int
	}{"same map": {sha(testMap), 0}, "different map": {sha("other"), 1}} {
		t.Run(name, func(t *testing.T) {
			api, e, bundle, mapFile := symbolsEnv(t, map[string]stubReply{
				"POST " + base:                  conflict,
				"GET " + base + "/" + bundleSum: {200, symbolFileJSON(bundleSum, tc.mapSum, "ready", "")},
			}, testMap)
			code := run(t, e, "symbols", "upload", "--platform", "android", "--bundle", bundle, "--map", mapFile)
			if code != tc.code || !strings.Contains(e.out.String(), "first source map for a bundle wins") {
				t.Fatalf("exit %d, out %s, err %s", code, e.out, e.errOut)
			}
			for _, r := range api.requests {
				if r.Method == "PUT" || strings.HasSuffix(r.Path, "/complete") {
					t.Fatalf("uploaded despite the conflict: %s %s", r.Method, r.Path)
				}
			}
		})
	}
}

func TestSymbolsUploadReportsARejectedMap(t *testing.T) {
	base := "/v1/apps/" + appID + "/symbols"
	bundleSum, mapSum := sha("hbc"), sha(testMap)
	_, e, bundle, mapFile := symbolsEnv(t, map[string]stubReply{
		"POST " + base:                  {409, `{"type":"about:blank","title":"Conflict","status":409,"code":"already_exists"}`},
		"GET " + base + "/" + bundleSum: {200, symbolFileJSON(bundleSum, mapSum, "rejected", `,"rejectReason":"mappings out of range"`)},
	}, testMap)
	if code := run(t, e, "symbols", "upload", "--platform", "android", "--bundle", bundle, "--map", mapFile); code != 1 || !strings.Contains(e.errOut.String(), "mappings out of range") {
		t.Fatalf("exit %d, err %s", code, e.errOut)
	}
}

func TestSymbolsUploadRefusesAnInvalidMapBeforeAnyRequest(t *testing.T) {
	for _, bad := range []string{`[]`, `{"version":2,"mappings":"AAAA"}`, `{"version":3}`, `{"version":3,"mappings":1}`, `not json`} {
		api, e, bundle, mapFile := symbolsEnv(t, map[string]stubReply{}, bad)
		code := run(t, e, "symbols", "upload", "--platform", "android", "--bundle", bundle, "--map", mapFile)
		if code != 1 || len(api.requests) != 0 || !strings.Contains(e.errOut.String(), `"version": 3`) {
			t.Errorf("%s: exit %d, %d requests, err %s", bad, code, len(api.requests), e.errOut)
		}
	}
}

func TestSymbolsCheck(t *testing.T) {
	path := "GET /v1/apps/" + appID + "/symbols/" + sha("hbc")
	for name, tc := range map[string]struct {
		reply stubReply
		code  int
	}{
		"ready":      {stubReply{200, symbolFileJSON(sha("hbc"), sha(testMap), "ready", "")}, 0},
		"processing": {stubReply{200, symbolFileJSON(sha("hbc"), sha(testMap), "processing", "")}, 3},
		"missing":    {stubReply{404, `{"type":"about:blank","title":"Not Found","status":404,"code":"not_found"}`}, 3},
	} {
		t.Run(name, func(t *testing.T) {
			_, e, bundle, _ := symbolsEnv(t, map[string]stubReply{path: tc.reply}, testMap)
			if code := run(t, e, "symbols", "check", "--platform", "android", "--bundle", bundle); code != tc.code {
				t.Fatalf("exit %d, out %s, err %s", code, e.out, e.errOut)
			}
		})
	}
}

func TestUpdateMapUploadWarnsWithoutTheScope(t *testing.T) {
	_, e, bundle, _ := symbolsEnv(t, map[string]stubReply{
		"POST /v1/apps/" + appID + "/symbols": {403, `{"type":"about:blank","title":"Forbidden","status":403,"code":"forbidden"}`},
	}, testMap)
	if err := os.WriteFile(bundle+".map", []byte(testMap), 0o644); err != nil {
		t.Fatal(err)
	}
	_, c, err := projectClient(e.Env, e.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	uploadBundleMap(context.Background(), e.Env, c, uuid.MustParse(appID), "android", bundle, sha("hbc"))
	if !strings.Contains(e.errOut.String(), "symbols:write") || !strings.Contains(e.errOut.String(), "still ships") {
		t.Fatalf("stderr = %s", e.errOut)
	}
}

func TestComposeMapsRunsReactNativesScript(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "node_modules", "react-native", "scripts", "compose-source-maps.js")
	_ = os.MkdirAll(filepath.Dir(script), 0o755)
	fake := `const fs=require('fs');const [a,b,,o]=process.argv.slice(2);fs.writeFileSync(o,JSON.stringify({version:3,mappings:"",from:[fs.readFileSync(a,'utf8'),fs.readFileSync(b,'utf8')]}))`
	if err := os.WriteFile(script, []byte(fake), 0o644); err != nil {
		t.Fatal(err)
	}
	hbc := filepath.Join(dir, "index.android.bundle")
	_ = os.WriteFile(hbc+".map", []byte("hermes"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "metro.map"), []byte("metro"), 0o644)
	e := newTestEnv(t, "", nil)
	if err := composeMaps(context.Background(), e.Env, dir, filepath.Join(dir, "metro.map"), hbc); err != nil {
		t.Fatalf("%v: %s", err, e.errOut)
	}
	b, _ := os.ReadFile(hbc + ".map")
	if string(b) != `{"version":3,"mappings":"","from":["metro","hermes"]}` {
		t.Fatalf("composed = %s", b)
	}
	if _, err := os.Stat(hbc + ".hermes.map"); err == nil {
		t.Fatal("hermesc's own map was left behind")
	}

	os.RemoveAll(filepath.Join(dir, "node_modules"))
	if err := composeMaps(context.Background(), e.Env, dir, "metro.map", hbc); err == nil || !strings.Contains(err.Error(), "npm install") {
		t.Fatalf("missing script: %v", err)
	}
}

// The store build the docs describe: Gradle's composed map is accepted as is and the bundle is the APK's bytes.
func TestBareRNReleaseOutputsAreUploadable(t *testing.T) {
	build := filepath.Join("..", "..", "examples", "bare-rn", "android", "app", "build", "generated")
	bundle := filepath.Join(build, "assets", "react", "release", "index.android.bundle")
	if _, err := os.Stat(bundle); err != nil {
		t.Skip("examples/bare-rn has no release build; run ./gradlew assembleRelease there")
	}
	if _, err := readSourceMap(filepath.Join(build, "sourcemaps", "react", "release", "index.android.bundle.map")); err != nil {
		t.Fatal(err)
	}
	sum, err := fileSHA256(bundle)
	if err != nil || len(sum) != 64 {
		t.Fatalf("sha256 = %q, %v", sum, err)
	}
	t.Logf("bundle sha256 %s", sum)
}

// androidSymbolRoutes answers one upload of kind for debugID straight to ready.
func androidSymbolRoutes(api *stubAPI, kind, debugID string) {
	base := "/v1/apps/" + appID + "/symbols"
	file := `{"debugId":"` + debugID + `","kind":"` + kind + `","platform":"android","mapSha256":"` + sha("x") +
		`","sizeBytes":1,"status":"ready","createTime":"2027-01-01T00:00:00Z"}`
	api.routes["POST "+base] = stubReply{200, `{"symbolFile":` + file + `,"upload":{"method":"PUT","url":"` + api.URL +
		`/upload","expireTime":"2027-01-01T00:15:00Z","headers":{}}}`}
	api.routes["PUT /upload"] = stubReply{200, ""}
	api.routes["POST "+base+"/"+debugID+"/complete"] = stubReply{200, file}
	api.routes["GET "+base+"/"+debugID] = stubReply{200, file}
}

func TestSymbolsUploadR8(t *testing.T) {
	api, e, _, _ := symbolsEnv(t, map[string]stubReply{}, testMap)
	androidSymbolRoutes(api, "r8_mapping", "42")
	mapping := writeTemp(t, "mapping.txt", []byte("# compiler: R8\ncom.example.Main -> a.a:\n    1:1:void main():5:5 -> a\n"))
	if code := run(t, e, "symbols", "upload", "--r8", mapping, "--app-build", "42"); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	create := api.requests[0]
	if create.Body["kind"] != "r8_mapping" || create.Body["debugId"] != "42" || create.Body["platform"] != "android" || create.Body["bundleSha256"] != nil {
		t.Fatalf("create body = %v", create.Body)
	}
	if !strings.Contains(e.out.String(), "R8 mapping ready for android app build 42") {
		t.Fatalf("output = %s", e.out)
	}
	for _, args := range [][]string{{"--r8", mapping}, {"--r8", mapping, "--app-build", "1.2"}, {"--r8", testMapFile(t), "--app-build", "4"}} {
		if code := run(t, e, append([]string{"symbols", "upload"}, args...)...); code == 0 {
			t.Errorf("%v: exit 0", args)
		}
	}
}

func testMapFile(t *testing.T) string { return writeTemp(t, "map.json", []byte(testMap)) }

func TestSymbolsUploadNativeConvertsAndUploadsTheLineTable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() { println(1) }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-ldflags=-B=0x0123456789abcdef", "-o", "libdemo.so", ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	api, e, _, _ := symbolsEnv(t, map[string]stubReply{}, testMap)
	androidSymbolRoutes(api, "native_lines", "0123456789abcdef")
	if code := run(t, e, "symbols", "upload", "--native", filepath.Join(dir, "libdemo.so")); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	create, upload := api.requests[0], api.requests[1]
	if create.Body["kind"] != "native_lines" || create.Body["debugId"] != "0123456789abcdef" || create.Body["mapSha256"] != sha(upload.Raw) {
		t.Fatalf("create body = %v", create.Body)
	}
	if !strings.HasPrefix(upload.Raw, "\x1f\x8b") {
		t.Fatal("the upload is not the gzip line table")
	}
	if code := run(t, e, "symbols", "upload", "--native", testMapFile(t)); code == 0 {
		t.Fatal("a non-ELF file uploaded")
	}

	before := len(api.requests)
	dartMap := writeTemp(t, "map.json", []byte(`["CheckoutError","ab"]`))
	if code := run(t, e, "symbols", "upload", "--native", filepath.Join(dir, "libdemo.so"), "--dart-obfuscation-map", dartMap); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	var kinds []any
	for _, r := range api.requests[before:] {
		if r.Body["kind"] != nil {
			kinds = append(kinds, r.Body["kind"])
			if r.Body["kind"] == "dart_obfuscation" && r.Body["debugId"] != "0123456789abcdef" {
				t.Fatalf("map create body = %v", r.Body)
			}
		}
	}
	if len(kinds) != 2 || kinds[1] != "dart_obfuscation" {
		t.Fatalf("created kinds = %v", kinds)
	}
	before = len(api.requests)
	if code := run(t, e, "symbols", "upload", "--native", filepath.Join(dir, "libdemo.so"), "--dart-obfuscation-map", writeTemp(t, "bad.json", []byte(`["a"]`))); code == 0 || len(api.requests) != before {
		t.Fatal("a bad map was sent")
	}
	if code := run(t, e, "symbols", "upload", "--dart-obfuscation-map", dartMap); code == 0 {
		t.Fatal("a map without --native uploaded")
	}
}

func TestSymbolsUploadDSYMConvertsEachArchitecture(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\n\nfunc main() { println(1) }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(t.TempDir(), "Shop.app.dSYM")
	dwarfDir := filepath.Join(bundle, "Contents", "Resources", "DWARF")
	if err := os.MkdirAll(dwarfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", filepath.Join(dwarfDir, "Shop"), ".")
	build.Dir = src
	build.Env = append(os.Environ(), "GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	f, err := os.Open(filepath.Join(dwarfDir, "Shop"))
	if err != nil {
		t.Fatal(err)
	}
	tabs, err := nativelines.FromMachO(f)
	f.Close()
	if err != nil || len(tabs) != 1 {
		t.Fatalf("tables = %v, %v", tabs, err)
	}
	api, e, _, _ := symbolsEnv(t, map[string]stubReply{}, testMap)
	androidSymbolRoutes(api, "native_lines", tabs[0].BuildID)
	if code := run(t, e, "symbols", "upload", "--dsym", bundle); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	create := api.requests[0]
	if create.Body["kind"] != "native_lines" || create.Body["platform"] != "ios" || create.Body["debugId"] != tabs[0].BuildID {
		t.Fatalf("create body = %v", create.Body)
	}
	if code := run(t, e, "symbols", "upload", "--dsym", t.TempDir()); code == 0 {
		t.Fatal("a folder that isn't a dSYM uploaded")
	}
	if code := run(t, e, "symbols", "upload", "--dsym", bundle, "--native", bundle); code == 0 {
		t.Fatal("--dsym with --native uploaded")
	}
}
