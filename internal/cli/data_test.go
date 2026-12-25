package cli

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// testRoot makes keys and an unsigned root for appID, returning the parsed
// root and the content and deployment key files.
func testRoot(t *testing.T, e testEnv) (*signing.Root, string, string) {
	t.Helper()
	dir := t.TempDir()
	for _, n := range []string{"root", "content", "deploy"} {
		run(t, e, "keys", "generate", "--out", filepath.Join(dir, n+".pem"))
	}
	out := filepath.Join(dir, "root.json")
	if code := run(t, e, "root", "create", "--version", "1", "--root-key", filepath.Join(dir, "root.pem.pub"),
		"--content-key", filepath.Join(dir, "content.pem.pub"), "--deployment-key", filepath.Join(dir, "deploy.pem.pub"), "--out", out); code != 0 {
		t.Fatalf("root create: exit %d, %s", code, e.errOut)
	}
	b, _ := os.ReadFile(out)
	r, err := signing.ParseRoot(b)
	if err != nil {
		t.Fatal(err)
	}
	return r, filepath.Join(dir, "content.pem"), filepath.Join(dir, "deploy.pem")
}

func dataManifest(t *testing.T, revisionID string, banner string) []byte {
	t.Helper()
	b, err := signing.BuildDataManifest(signing.DataManifest{DataVersion: 1, AppID: appID, Platform: "android", RevisionID: revisionID,
		Schema: signing.SchemaRef{Name: "app-config", Major: 1}, CreatedAt: "2027-01-01T00:00:00Z",
		Config: map[string]signing.TypedValue{"banner": {Type: "string", Value: jsontext.Value(`"` + banner + `"`)}, "max": {Type: "int", Value: jsontext.Value("5")}}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func revisionJSONFor(id string, number int, status string, payload []byte) string {
	sum := sha256.Sum256(payload)
	return `{"id":"` + id + `","number":` + itoa(number) + `,"platform":"android","schema":{"name":"app-config","major":1},"status":"` + status +
		`","payload":"` + base64.StdEncoding.EncodeToString(payload) + `","payloadSha256":"` + hex.EncodeToString(sum[:]) +
		`","rootVersion":1,"createdBy":"api_token","createTime":"2027-01-01T00:00:00Z"}`
}

const testDataFile = `{"platform":"android","schema":{"name":"app-config","major":1},"values":{"banner":"Hello","max":5},"flags":[],"resources":[]}`

func TestDataPushThenSignSendsAVerifiableEnvelope(t *testing.T) {
	revID := uuid.NewString()
	payload := dataManifest(t, revID, "Hello")
	base := "/v1/apps/" + appID + "/data/revisions"
	api := newStubAPI(t, map[string]stubReply{
		"POST " + base:                  {201, revisionJSONFor(revID, 3, "draft", payload)},
		"GET " + base + "/3":            {200, revisionJSONFor(revID, 3, "draft", payload)},
		"POST " + base + "/3/signature": {200, revisionJSONFor(revID, 3, "signed", payload)},
	})
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
	root, content, _ := testRoot(t, e)
	if err := os.WriteFile(filepath.Join(e.WorkDir, "data.json"), []byte(testDataFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(t, e, "data", "push"); code != 0 || !strings.Contains(e.out.String(), "Revision #3 drafted") {
		t.Fatalf("data push: exit %d, %s %s", code, e.out, e.errOut)
	}
	if code := run(t, e, "data", "sign", "3", "--key", content); code != 0 {
		t.Fatalf("data sign: exit %d, %s", code, e.errOut)
	}
	var drafted, signed string
	for _, r := range api.requests {
		if strings.Contains(r.Raw, "PRIVATE KEY") {
			t.Fatalf("%s %s sent a private key", r.Method, r.Path)
		}
		switch r.Method + " " + r.Path {
		case "POST " + base:
			drafted = r.Raw
		case "POST " + base + "/3/signature":
			signed = r.Raw
		}
	}
	if !strings.Contains(drafted, `"values":{"banner":"Hello","max":5}`) || !strings.Contains(drafted, `"schema":{"major":1,"name":"app-config"}`) {
		t.Fatalf("draft body %s", drafted)
	}
	env, err := signing.ParseEnvelope([]byte(signed), signing.MaxDataEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := signing.VerifyData(root, env, time.Now()); err != nil {
		t.Fatalf("the signed revision does not verify against the root: %v", err)
	}
}

func TestDataSignRefusesARevisionThatDiffersFromTheFile(t *testing.T) {
	revID := uuid.NewString()
	payload := dataManifest(t, revID, "Tampered")
	base := "/v1/apps/" + appID + "/data/revisions"
	api := newStubAPI(t, map[string]stubReply{"GET " + base + "/3": {200, revisionJSONFor(revID, 3, "draft", payload)}})
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
	_, content, _ := testRoot(t, e)
	_ = os.WriteFile(filepath.Join(e.WorkDir, "data.json"), []byte(testDataFile), 0o644)
	if code := run(t, e, "data", "sign", "3", "--key", content); code != 1 || !strings.Contains(e.errOut.String(), `value "banner" differs`) {
		t.Fatalf("exit %d, %s", code, e.errOut)
	}
	for _, r := range api.requests {
		if r.Method == "POST" {
			t.Fatal("a signature was sent for a revision that differs from the file")
		}
	}
}

func TestDataResourceAddRefusesExecutablesBeforeCallingTheAPI(t *testing.T) {
	api := newStubAPI(t, nil)
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
	for _, name := range []string{"payload.js", "lib.SO", "classes.dex"} {
		path := filepath.Join(t.TempDir(), name)
		_ = os.WriteFile(path, []byte("x"), 0o644)
		if code := run(t, e, "data", "resource", "add", path, "--type", "text/plain"); code != 1 || !strings.Contains(e.errOut.String(), "executable") {
			t.Fatalf("%s: exit %d, %s", name, code, e.errOut)
		}
	}
	if len(api.requests) != 0 {
		t.Fatal("the API was called for an executable file")
	}
}

func TestDeploySignForADataDeploymentChecksTheRevision(t *testing.T) {
	depID, revID, stepID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	content := dataManifest(t, revID, "Hello")
	sum := sha256.Sum256(content)
	doc := func(revision, digest string, bp int) []byte {
		b, err := signing.BuildDataDeployment(signing.DataDeployment{DeploymentVersion: 1, DeploymentID: depID, AppID: appID, Platform: "android",
			Schema: signing.SchemaRef{Name: "app-config", Major: 1}, Channel: "production", Generation: 2, Action: signing.ActionActivate,
			RevisionID: revision, ContentDigest: digest, RolloutBasisPoints: bp, RolloutSeed: "seed-for-cli-tests-01",
			NotBefore: "2027-01-01T00:00:00Z", ExpiresAt: "2027-04-01T00:00:00Z", PolicyVersion: 1, ApprovalDigest: strings.Repeat("d", 64)})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	good := hex.EncodeToString(sum[:])
	base := "/v1/apps/" + appID + "/deployments/" + depID
	for _, tt := range []struct {
		name, want string
		doc        []byte
	}{
		{"matching document", "", doc(revID, good, 500)},
		{"another revision", "another deployment", doc(uuid.NewString(), good, 500)},
		{"other data", "other data", doc(revID, strings.Repeat("e", 64), 500)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dep := `{"id":"` + depID + `","track":"data","platform":"android","channel":"production","revisionNumber":3,"schema":{"name":"app-config","major":1},` +
				`"state":"approved","maxBasisPoints":2500,"currentBasisPoints":0,"latestGeneration":1,"approvalRequired":false,` +
				`"requestedBy":"api_token","createTime":"2027-01-01T00:00:00Z","steps":[` + stepJSONFor(stepID, 2, 500, tt.doc) + `]}`
			api := newStubAPI(t, map[string]stubReply{
				"GET " + base: {200, dep},
				"GET /v1/apps/" + appID + "/data/revisions/3": {200, revisionJSONFor(revID, 3, "signed", content)},
				"POST " + base + "/steps/" + stepID + "/signature": {200, `{"id":"` + stepID + `","generation":2,"action":"activate","basisPoints":500,"status":"published",` +
					`"payloadSha256":"` + strings.Repeat("a", 64) + `","expireTime":"2027-04-01T00:00:00Z","createTime":"2027-01-01T00:00:00Z"}`},
			})
			e := loggedIn(t, api)
			_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
			_, _, deployKey := testRoot(t, e)
			code := run(t, e, "deploy", "sign", depID, "--key", deployKey)
			var posted string
			for _, r := range api.requests {
				if r.Method == "POST" {
					posted = r.Raw
				}
			}
			if tt.want != "" {
				if code != 1 || !strings.Contains(e.errOut.String(), tt.want) || posted != "" {
					t.Fatalf("exit %d, %q, posted %v; want refusal %q", code, e.errOut, posted != "", tt.want)
				}
				return
			}
			if code != 0 {
				t.Fatalf("exit %d: %s", code, e.errOut)
			}
			env, err := signing.ParseEnvelope([]byte(posted), signing.MaxDataDeployEnvelope)
			if err != nil || env.PayloadType != signing.DataDeployType {
				t.Fatalf("posted body is not a data deployment envelope: %v", err)
			}
		})
	}
}

func TestParseSchemaRef(t *testing.T) {
	if r, err := parseSchemaRef("app-config@2"); err != nil || r.Name != "app-config" || r.Major != 2 {
		t.Fatalf("%v %v", r, err)
	}
	for _, bad := range []string{"app-config", "app-config@0", "App@1", "@1", "a@b"} {
		if _, err := parseSchemaRef(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDeployCreateDataSendsTheRevisionNumber(t *testing.T) {
	depID := uuid.NewString()
	api := newStubAPI(t, map[string]stubReply{
		"POST /v1/apps/" + appID + "/deployments": {201, `{"id":"` + depID + `","track":"data","platform":"android","channel":"production","revisionNumber":3,` +
			`"schema":{"name":"app-config","major":1},"state":"approved","maxBasisPoints":2500,"currentBasisPoints":0,"latestGeneration":0,` +
			`"approvalRequired":false,"requestedBy":"api_token","createTime":"2027-01-01T00:00:00Z"}`},
		"GET /v1/apps/" + appID + "/data/revisions/3": {200, revisionJSONFor(uuid.NewString(), 3, "signed", []byte("{}"))},
	})
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
	if code := run(t, e, "deploy", "create", "--track", "data", "--revision", "3", "--update", uuid.NewString(), "--channel", "production", "--max-percent", "25"); code != 1 {
		t.Fatalf("--update with --track data: exit %d", code)
	}
	if code := run(t, e, "deploy", "create", "--track", "data", "--revision", "3", "--schema", "app-config@1", "--channel", "production", "--max-percent", "25"); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	if body := api.requests[len(api.requests)-1].Raw; !strings.Contains(body, `"revisionNumber":3`) || strings.Contains(body, "updateId") {
		t.Fatalf("body %s", body)
	}
	if !strings.Contains(e.out.String(), "revision #3 (app-config@1)") {
		t.Fatalf("output %s", e.out)
	}
	if code := run(t, e, "deploy", "create", "--track", "data", "--revision", "3", "--schema", "app-config@2", "--channel", "production", "--max-percent", "25"); code != 1 ||
		!strings.Contains(e.errOut.String(), "not app-config@2") {
		t.Fatalf("schema mismatch: exit %d, %s", code, e.errOut)
	}
	if last := api.requests[len(api.requests)-1]; last.Method == "POST" {
		t.Fatal("a schema mismatch still created a deployment")
	}
}
