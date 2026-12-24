//go:build integration

package integration

import (
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// trust is one customer's keys for an app: root, content and deployment.
type trust struct{ root, content, deploy *ecdsa.PrivateKey }

func newTrust(t *testing.T) trust {
	t.Helper()
	k := func() *ecdsa.PrivateKey {
		key, err := signing.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	return trust{k(), k(), k()}
}

func keyID(t *testing.T, k *ecdsa.PrivateKey) string {
	t.Helper()
	id, err := signing.KeyID(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// rootPayload is a root document for app listing tr's keys.
func rootPayload(t *testing.T, app string, version int64, expires time.Time, tr trust) []byte {
	t.Helper()
	r := signing.Root{Schema: 1, Version: version, AppID: app, ExpiresAt: expires.UTC().Format("2006-01-02T15:04:05Z"), Keys: map[string]signing.RootKey{}}
	for _, k := range []*ecdsa.PrivateKey{tr.root, tr.content, tr.deploy} {
		pk, _ := signing.PublicKeyBase64(&k.PublicKey)
		r.Keys[keyID(t, k)] = signing.RootKey{Alg: signing.Alg, PublicKey: pk}
	}
	r.Roles = signing.Roles{
		Root: signing.Role{KeyIDs: []string{keyID(t, tr.root)}, Threshold: 1}, Content: signing.Role{KeyIDs: []string{keyID(t, tr.content)}, Threshold: 1},
		Deployment: signing.DeploymentRole{KeyIDs: []string{keyID(t, tr.deploy)}, Threshold: 1, Channels: []string{"production", "staging"}},
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// envelope signs payload with each key, locally, as the CLI does.
func envelope(t *testing.T, payloadType string, payload []byte, signers ...*ecdsa.PrivateKey) json.RawMessage {
	t.Helper()
	e := signing.NewEnvelope(payloadType, payload)
	for _, k := range signers {
		if err := e.Sign(k); err != nil {
			t.Fatal(err)
		}
	}
	b, err := e.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func yearFromNow() time.Time { return time.Now().Add(365 * 24 * time.Hour) }

// pushFirstRoot uploads version 1 of tr's root for app and fails the test otherwise.
func pushFirstRoot(t *testing.T, srv *httptest.Server, token, app string, tr trust) {
	t.Helper()
	env := envelope(t, signing.RootType, rootPayload(t, app, 1, yearFromNow(), tr), tr.root)
	if code, body := rest(t, srv, "POST", "/v1/apps/"+app+"/roots", token, env); code != 201 {
		t.Fatalf("push root v1 = %d %v", code, body)
	}
}

// registerRuntime registers an Android store build and returns its runtime ID.
func registerRuntime(t *testing.T, srv *httptest.Server, token, app string) string {
	t.Helper()
	code, body := rest(t, srv, "POST", "/v1/apps/"+app+"/releases", token, release("android", "1.0.0", "1", inputs(fingerprint.Android)))
	if code != 201 {
		t.Fatalf("register release = %d %v", code, body)
	}
	return body["release"].(map[string]any)["runtimeId"].(string)
}

// verifiedArtifact uploads data and waits until the worker verified it.
func verifiedArtifact(t *testing.T, srv *httptest.Server, token, app, kind string, data []byte) string {
	t.Helper()
	id := upload(t, srv, token, app, kind, data, data)
	if a := settled(t, srv, token, app, id); a["status"] != "verified" {
		t.Fatalf("artifact = %v, want verified", a)
	}
	return id
}

// payloadOf decodes an update's manifest bytes from a REST answer.
func payloadOf(t *testing.T, u map[string]any) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(u["payload"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func file(path, artifactID string) map[string]any {
	return map[string]any{"path": path, "artifactId": artifactID}
}

func draftBody(runtime string, files ...map[string]any) map[string]any {
	return map[string]any{"platform": "android", "runtimeId": runtime, "format": "rn-hermes-bundle-v1", "files": files}
}
