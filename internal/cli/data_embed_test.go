package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const orgID = "0193d5a5-0000-7000-8000-0000000000bb"

// signedTestRoot returns a self-signed root envelope for appID as the API's roots/latest data.
func signedTestRoot(t *testing.T, e testEnv) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range []string{"root", "content", "deploy"} {
		run(t, e, "keys", "generate", "--out", filepath.Join(dir, n+".pem"))
	}
	payload, envFile := filepath.Join(dir, "root.json"), filepath.Join(dir, "root.env.json")
	run(t, e, "root", "create", "--version", "1", "--root-key", filepath.Join(dir, "root.pem.pub"),
		"--content-key", filepath.Join(dir, "content.pem.pub"), "--deployment-key", filepath.Join(dir, "deploy.pem.pub"), "--out", payload)
	if code := run(t, e, "sign", "--type", "root", "--key", filepath.Join(dir, "root.pem"), "--in", payload, "--out", envFile); code != 0 {
		t.Fatalf("sign root: exit %d, %s", code, e.errOut)
	}
	env, _ := os.ReadFile(envFile)
	return `{"version":1,"envelope":` + string(env) + `,"createTime":"2027-01-01T00:00:00Z","expireTime":"2099-01-01T00:00:00Z"}`
}

func TestDataEmbedWritesDefaultsAndTheRoot(t *testing.T) {
	keys := `[{"key":"home.title","type":"string","default":"Welcome"},{"key":"maxItems","type":"int","default":20},` +
		`{"key":"theme","type":"json","default":{"dark":false}}]`
	routes := map[string]stubReply{
		"GET /v1/token": {200, `{"organizationId":"` + orgID + `","tokenId":"` + uuid.NewString() + `","scopes":["data:read"]}`},
		"GET /v1/apps/" + appID + "/data/schemas/demo/1": {200, `{"name":"demo","major":1,"keys":` + keys + `,"createTime":"2027-01-01T00:00:00Z"}`},
	}
	api := newStubAPI(t, routes)
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
	routes["GET /v1/apps/"+appID+"/roots/latest"] = stubReply{200, signedTestRoot(t, e)}

	if code := run(t, e, "data", "embed", "--schema", "demo@1", "--platform", "ios", "--delivery-url", "http://127.0.0.1:8082"); code != 0 {
		t.Fatalf("data embed: exit %d, %s", code, e.errOut)
	}
	b, err := os.ReadFile(filepath.Join(e.WorkDir, "patchpilot", "ios", "PatchPilotData.embedded.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Format                                       int
		DeliveryURL, OrganizationID, AppID, Platform string
		Channel                                      string
		Schema                                       struct {
			Name  string
			Major int
		}
		Defaults map[string]struct {
			Type  string
			Value json.RawMessage
		}
		Root       struct{ PayloadType string }
		AppStoreID *string
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if f.Format != 1 || f.OrganizationID != orgID || f.AppID != appID || f.Platform != "ios" || f.Channel != "production" ||
		f.Schema.Name != "demo" || f.Schema.Major != 1 || f.Root.PayloadType != "application/vnd.patchpilot.root.v1+json" {
		t.Fatalf("embedded file %s", b)
	}
	if d := f.Defaults["maxItems"]; d.Type != "int" || string(d.Value) != "20" || len(f.Defaults) != 3 ||
		string(f.Defaults["theme"].Value) != `{"dark":false}` {
		t.Fatalf("defaults %s", b)
	}

	if f.AppStoreID != nil {
		t.Fatalf("appStoreId without --app-store-id: %s", b)
	}

	if code := run(t, e, "data", "embed", "--schema", "demo@1", "--platform", "ios", "--delivery-url", "http://127.0.0.1:8082",
		"--app-store-id", "1234567890"); code != 0 {
		t.Fatalf("data embed --app-store-id: exit %d, %s", code, e.errOut)
	}
	b, _ = os.ReadFile(filepath.Join(e.WorkDir, "patchpilot", "ios", "PatchPilotData.embedded.json"))
	if !strings.Contains(string(b), `"appStoreId":"1234567890"`) {
		t.Fatalf("appStoreId missing: %s", b)
	}
	for _, args := range [][]string{{"--platform", "ios", "--app-store-id", "id123"}, {"--platform", "android", "--app-store-id", "1234567890"}} {
		if code := run(t, e, append([]string{"data", "embed", "--schema", "demo@1", "--delivery-url", "https://d.example.com"}, args...)...); code != 1 ||
			!strings.Contains(e.errOut.String(), "app-store-id") {
			t.Fatalf("%v: exit %d, %s", args, code, e.errOut)
		}
	}

	if code := run(t, e, "data", "embed", "--schema", "demo@1", "--platform", "ios", "--delivery-url", "http://10.0.2.2:8082"); code != 1 ||
		!strings.Contains(e.errOut.String(), "https") {
		t.Fatalf("a non-loopback http URL: exit %d, %s", code, e.errOut)
	}
}
