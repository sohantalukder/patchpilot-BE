package cli

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

func run(t *testing.T, e testEnv, args ...string) int {
	t.Helper()
	return Run(context.Background(), args, e.Env)
}

func TestKeysGenerateKeepsThePrivateKeyPrivate(t *testing.T) {
	e := newTestEnv(t, "", nil)
	key := filepath.Join(t.TempDir(), "content.pem")
	if code := run(t, e, "keys", "generate", "--out", key); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	st, err := os.Stat(key)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("private key mode = %v (%v), want 0600", st.Mode().Perm(), err)
	}
	if strings.Contains(e.out.String(), "PRIVATE") {
		t.Fatal("the private key was printed")
	}
	if code := run(t, e, "keys", "generate", "--out", key); code != 1 || !strings.Contains(e.errOut.String(), "refusing to overwrite") {
		t.Fatalf("second generate: exit %d, %s", code, e.errOut)
	}
}

func TestSignRefusesReadableKeysAndInvalidPayloads(t *testing.T) {
	e := newTestEnv(t, "", nil)
	dir := t.TempDir()
	key := filepath.Join(dir, "k.pem")
	run(t, e, "keys", "generate", "--out", key)
	junk := filepath.Join(dir, "junk.json")
	_ = os.WriteFile(junk, []byte(`{"hello":"world"}`), 0o644)
	if code := run(t, e, "sign", "--type", "content", "--key", key, "--in", junk, "--out", junk+".sig"); code != 1 || !strings.Contains(e.errOut.String(), "refusing to sign") {
		t.Fatalf("signing junk: exit %d, %s", code, e.errOut)
	}
	_ = os.Chmod(key, 0o644)
	if code := run(t, e, "sign", "--type", "content", "--key", key, "--in", junk, "--out", junk+".sig"); code != 1 || !strings.Contains(e.errOut.String(), "readable by other users") {
		t.Fatalf("readable key: exit %d, %s", code, e.errOut)
	}
}

func TestRootCreateAndSignMakeAVerifiableFirstRoot(t *testing.T) {
	e := newTestEnv(t, "", nil)
	if err := saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, n := range []string{"root", "content", "deploy"} {
		run(t, e, "keys", "generate", "--out", filepath.Join(dir, n+".pem"))
	}
	payload, envFile := filepath.Join(dir, "root.json"), filepath.Join(dir, "root.env.json")
	if code := run(t, e, "root", "create", "--version", "1", "--root-key", filepath.Join(dir, "root.pem.pub"),
		"--content-key", filepath.Join(dir, "content.pem.pub"), "--deployment-key", filepath.Join(dir, "deploy.pem.pub"), "--out", payload); code != 0 {
		t.Fatalf("root create: exit %d, %s", code, e.errOut)
	}
	if code := run(t, e, "sign", "--type", "root", "--key", filepath.Join(dir, "root.pem"), "--in", payload, "--out", envFile); code != 0 {
		t.Fatalf("sign: exit %d, %s", code, e.errOut)
	}
	raw, _ := os.ReadFile(envFile)
	env, err := signing.ParseEnvelope(raw, signing.MaxRootEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	r, err := signing.VerifyRoot(nil, env, time.Now())
	if err != nil || r.AppID != appID {
		t.Fatalf("VerifyRoot = %v, %v", r, err)
	}
	// Signing with the content key adds a second signature, which doesn't count for the root role.
	run(t, e, "sign", "--type", "root", "--key", filepath.Join(dir, "content.pem"), "--in", envFile, "--out", envFile)
	raw, _ = os.ReadFile(envFile)
	env, _ = signing.ParseEnvelope(raw, signing.MaxRootEnvelope)
	if len(env.Signatures) != 2 {
		t.Fatalf("%d signatures, want 2", len(env.Signatures))
	}
}

// draftManifest is a manifest the stub API returns for an update.
func draftManifest(t *testing.T, app, updateID string) []byte {
	t.Helper()
	b, err := signing.BuildManifest(signing.Manifest{ManifestVersion: 1, AppID: app, Platform: "android", RuntimeID: uuid.NewString(),
		UpdateID: updateID, Format: signing.FormatRNHermesV1, Entry: "index.android.bundle", CreatedAt: "2027-01-01T00:00:00Z",
		Artifacts: []signing.Artifact{{Path: "index.android.bundle", SHA256: strings.Repeat("a", 64), SizeBytes: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestUpdateSignSendsOnlyAnEnvelope(t *testing.T) {
	updateID := uuid.NewString()
	payload := draftManifest(t, appID, updateID)
	base := "/v1/apps/" + appID + "/updates/" + updateID
	api := newStubAPI(t, map[string]stubReply{
		"GET " + base: {200, `{"id":"` + updateID + `","platform":"android","runtimeId":"` + uuid.NewString() + `","format":"rn-hermes-bundle-v1","status":"draft",` +
			`"payload":"` + base64.StdEncoding.EncodeToString(payload) + `","payloadSha256":"` + strings.Repeat("b", 64) + `","artifactCount":1,"createdBy":"api_token","createTime":"2027-01-01T00:00:00Z"}`},
		"POST " + base + "/signature": {200, `{"id":"` + updateID + `","platform":"android","runtimeId":"` + uuid.NewString() + `","format":"rn-hermes-bundle-v1","status":"signed",` +
			`"payloadSha256":"` + strings.Repeat("b", 64) + `","artifactCount":1,"rootVersion":1,"createdBy":"api_token","createTime":"2027-01-01T00:00:00Z"}`},
	})
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
	key := filepath.Join(t.TempDir(), "content.pem")
	run(t, e, "keys", "generate", "--out", key)
	if code := run(t, e, "update", "sign", updateID, "--key", key); code != 0 {
		t.Fatalf("update sign: exit %d, %s", code, e.errOut)
	}
	var sent string
	for _, r := range api.requests {
		if strings.Contains(r.Raw, "PRIVATE KEY") {
			t.Fatalf("%s %s sent a private key", r.Method, r.Path)
		}
		if r.Method == "POST" {
			sent = r.Raw
		}
	}
	env, err := signing.ParseEnvelope([]byte(sent), signing.MaxContentEnvelope)
	if err != nil {
		t.Fatalf("signature body is not an envelope: %v", err)
	}
	got, _ := env.PayloadBytes()
	pubPEM, _ := os.ReadFile(key + ".pub")
	pub, _ := signing.ParsePublicKeyPEM(pubPEM)
	id, _ := signing.KeyID(pub)
	if string(got) != string(payload) || env.PayloadType != signing.ContentType || env.Signatures[0].KeyID != id {
		t.Fatal("the envelope does not carry the draft's exact payload signed by the given key")
	}
}

func TestUpdateSignRefusesAManifestForAnotherApp(t *testing.T) {
	updateID := uuid.NewString()
	payload := draftManifest(t, uuid.NewString(), updateID)
	base := "/v1/apps/" + appID + "/updates/" + updateID
	api := newStubAPI(t, map[string]stubReply{
		"GET " + base: {200, `{"id":"` + updateID + `","platform":"android","runtimeId":"` + uuid.NewString() + `","format":"rn-hermes-bundle-v1","status":"draft",` +
			`"payload":"` + base64.StdEncoding.EncodeToString(payload) + `","payloadSha256":"` + strings.Repeat("b", 64) + `","artifactCount":1,"createdBy":"api_token","createTime":"2027-01-01T00:00:00Z"}`},
	})
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
	key := filepath.Join(t.TempDir(), "content.pem")
	run(t, e, "keys", "generate", "--out", key)
	if code := run(t, e, "update", "sign", updateID, "--key", key); code != 1 || !strings.Contains(e.errOut.String(), "another app") {
		t.Fatalf("exit %d, %s", code, e.errOut)
	}
	for _, r := range api.requests {
		if r.Method == "POST" {
			t.Fatal("a signature was sent for a foreign manifest")
		}
	}
}

func TestCheckDraftRefusesAnyDifference(t *testing.T) {
	bundle := newLocalFile("index.android.bundle", "hermes_bundle", []byte("bytes"))
	runtime, update := uuid.NewString(), uuid.NewString()
	good, _ := signing.BuildManifest(signing.Manifest{ManifestVersion: 1, AppID: appID, Platform: "android", RuntimeID: runtime, UpdateID: update,
		Format: signing.FormatRNHermesV1, Entry: bundle.path, CreatedAt: "2027-01-01T00:00:00Z",
		Artifacts: []signing.Artifact{{Path: bundle.path, SHA256: bundle.sha256, SizeBytes: int64(len(bundle.data))}}})
	if err := checkDraft(good, appID, "android", runtime, []localFile{bundle}); err != nil {
		t.Fatalf("matching draft refused: %v", err)
	}
	altered := newLocalFile(bundle.path, "hermes_bundle", []byte("bytez"))
	cases := map[string]error{
		"other bytes":   checkDraft(good, appID, "android", runtime, []localFile{altered}),
		"other runtime": checkDraft(good, appID, "android", uuid.NewString(), []localFile{bundle}),
		"other app":     checkDraft(good, uuid.NewString(), "android", runtime, []localFile{bundle}),
		"extra file":    checkDraft(good, appID, "android", runtime, []localFile{bundle, newLocalFile("a.json", "asset", []byte("{}"))}),
	}
	for name, err := range cases {
		if err == nil {
			t.Errorf("%s: draft accepted", name)
		}
	}
}

func TestPutRefusesPlainHTTPToOtherHosts(t *testing.T) {
	e := newTestEnv(t, "", nil)
	for _, u := range []string{"http://storage.example.com/x", "ftp://x/y", "https://user:pw@storage.example.com/x"} {
		if err := put(context.Background(), e.Env, u, nil, []byte("x")); err == nil {
			t.Errorf("put(%s) accepted", u)
		}
	}
}
