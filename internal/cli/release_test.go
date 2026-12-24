package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
)

const appID = "0193d5a5-0000-7000-8000-0000000000aa"

func loggedIn(t *testing.T, api *stubAPI) testEnv {
	t.Helper()
	return newTestEnv(t, "", map[string]string{envToken: testToken, envAPIURL: api.URL})
}

func TestInitLinksTheProjectByAppSlug(t *testing.T) {
	api := newStubAPI(t, map[string]stubReply{"GET /v1/apps": {200, `{"apps":[{"id":"` + appID + `","name":"Shop","slug":"shop","framework":"react_native_bare","createTime":"2026-12-24T00:00:00Z","platforms":{"android":"com.example.shop"}}]}`}})
	e := loggedIn(t, api)
	writeProject(t, e.WorkDir)
	if code := e.run("init", "--app", "shop"); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	p, err := loadProject(e.WorkDir)
	if err != nil || p.AppID.String() != appID || p.AppSlug != "shop" {
		t.Fatalf("project = %+v, %v", p, err)
	}
	b, _ := os.ReadFile(filepath.Join(e.WorkDir, projectFile))
	if strings.Contains(string(b), "ppat_") {
		t.Fatal("patchpilot.json must hold no token")
	}
	if code := e.run("init", "--app", "missing"); code != 1 || !strings.Contains(e.errOut.String(), "shop") {
		t.Fatalf("unknown slug should list the apps: %d %s", code, e.errOut)
	}
}

func TestInitRefusesExpoBeforeCallingTheAPI(t *testing.T) {
	api := newStubAPI(t, map[string]stubReply{})
	e := loggedIn(t, api)
	writeProject(t, e.WorkDir)
	_ = os.WriteFile(filepath.Join(e.WorkDir, "package.json"), []byte(`{"dependencies":{"react-native":"0.89.1","expo":"55.0.0"}}`), 0o644)
	if code := e.run("init", "--app", "shop"); code != 1 || !strings.Contains(e.errOut.String(), "Expo") || len(api.requests) != 0 {
		t.Fatalf("exit %d, %d requests, stderr %s", code, len(api.requests), e.errOut)
	}
}

func TestReleaseRegisterSendsInputsNotAFingerprint(t *testing.T) {
	registered := `{"newRuntime":true,"release":{"id":"0193d5a5-0000-7000-8000-0000000000bb","platform":"android","version":"1.4.0","build":"42",` +
		`"runtimeId":"0193d5a5-0000-7000-8000-0000000000cc","fingerprint":"rn1-` + strings.Repeat("f", 64) + `","createdBy":"api_token","createTime":"2026-12-24T00:00:00Z"}}`
	api := newStubAPI(t, map[string]stubReply{"POST /v1/apps/" + appID + "/releases": {201, registered}})
	e := loggedIn(t, api)
	writeProject(t, e.WorkDir)
	if err := saveProject(e.WorkDir, projectConfig{AppSlug: "shop", AppID: mustUUID(appID)}); err != nil {
		t.Fatal(err)
	}
	if code := e.run("release", "register", "--platform", "android", "--version", "1.4.0", "--build", "42"); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	body := api.requests[0].Body
	runtime := body["runtime"].(map[string]any)
	if _, sent := body["fingerprint"]; sent || runtime["frameworkVersion"] != "0.89.1" || runtime["buildVariant"] != "release" {
		t.Fatalf("body = %v", body)
	}
	want, _ := fingerprint.Collect(e.WorkDir, "android", "release")
	if runtime["nativeSourceDigest"] != want.NativeSourceDigest {
		t.Fatal("the CLI must send the collected inputs")
	}
	if !strings.Contains(e.out.String(), "new runtime") || !strings.Contains(e.out.String(), "1.4.0") {
		t.Fatalf("output = %s", e.out)
	}
}

func TestReleaseRegisterExplainsAPIRefusals(t *testing.T) {
	api := newStubAPI(t, map[string]stubReply{"POST /v1/apps/" + appID + "/releases": {409,
		`{"type":"about:blank","title":"Conflict","status":409,"code":"already_exists","detail":"already exists: android 1.4.0 (42) is already registered"}`}})
	e := loggedIn(t, api)
	writeProject(t, e.WorkDir)
	_ = saveProject(e.WorkDir, projectConfig{AppSlug: "shop", AppID: mustUUID(appID)})
	if code := e.run("release", "register", "--platform", "android", "--version", "1.4.0", "--build", "42"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(e.errOut.String(), "already registered") {
		t.Fatalf("stderr = %s", e.errOut)
	}
}
