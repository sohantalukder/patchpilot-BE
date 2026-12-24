//go:build integration

package integration

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

func TestRootChain(t *testing.T) {
	srv := customerServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Roots").GetId()
	app := newApp(t, srv, owner, org, slugFor("root")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "roots:write")
	path := "/v1/apps/" + app + "/roots"
	v1, v2 := newTrust(t), newTrust(t)

	if code, body := rest(t, srv, "GET", path+"/latest", token, nil); code != 409 || body["code"] != "no_root" {
		t.Fatalf("latest before any root = %d %v", code, body)
	}
	pushFirstRoot(t, srv, token, app, v1)
	code, latest := rest(t, srv, "GET", path+"/latest", token, nil)
	if code != 200 || latest["version"] != float64(1) {
		t.Fatalf("latest = %d %v", code, latest)
	}

	refused := []struct {
		name, want string
		env        json.RawMessage
	}{
		{"version 1 again", "version", envelope(t, signing.RootType, rootPayload(t, app, 1, yearFromNow(), v1), v1.root)},
		{"rotation without the old root key", "threshold", envelope(t, signing.RootType, rootPayload(t, app, 2, yearFromNow(), v2), v2.root)},
		{"rotation without the new root key", "threshold", envelope(t, signing.RootType, rootPayload(t, app, 2, yearFromNow(), v2), v1.root)},
		{"another app's root", "app", envelope(t, signing.RootType, rootPayload(t, uuid.NewString(), 2, yearFromNow(), v2), v1.root, v2.root)},
		{"expired root", "expired", envelope(t, signing.RootType, rootPayload(t, app, 2, time.Now().Add(-time.Hour), v2), v1.root, v2.root)},
		{"content payload type", "payload_type", envelope(t, signing.ContentType, rootPayload(t, app, 2, yearFromNow(), v2), v1.root, v2.root)},
		{"one payload byte altered", "signature", tamper(t, envelope(t, signing.RootType, rootPayload(t, app, 2, yearFromNow(), v2), v1.root, v2.root))},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			code, body := rest(t, srv, "POST", path, token, tt.env)
			if code != 400 || !strings.Contains(body["detail"].(string), tt.want) {
				t.Fatalf("= %d %v, want 400 %s", code, body, tt.want)
			}
		})
	}
	if code, body := rest(t, srv, "POST", path, token, json.RawMessage(`{"key":"-----BEGIN PRIVATE KEY-----\nMIG...\n-----END PRIVATE KEY-----"}`)); code != 400 || !strings.Contains(body["detail"].(string), "never send private keys") {
		t.Fatalf("private key body = %d %v", code, body)
	}

	rotation := envelope(t, signing.RootType, rootPayload(t, app, 2, yearFromNow(), v2), v1.root, v2.root)
	if code, body := rest(t, srv, "POST", path, token, rotation); code != 201 || body["version"] != float64(2) {
		t.Fatalf("rotation = %d %v", code, body)
	}
	_, latest = rest(t, srv, "GET", path+"/latest", token, nil)
	if latest["version"] != float64(2) {
		t.Fatalf("latest after rotation = %v", latest["version"])
	}
	if strings.Count(auditOutcomes(t, uuid.MustParse(org), "root.upload"), "failure") < len(refused) {
		t.Error("refused roots are not all audited")
	}

	// Scopes and tenants.
	readOnly := mintToken(t, srv, owner, org, "apps:read")
	v3 := envelope(t, signing.RootType, rootPayload(t, app, 3, yearFromNow(), v2), v2.root)
	if code, _ := rest(t, srv, "POST", path, readOnly, v3); code != 403 {
		t.Errorf("push without roots:write = %d, want 403", code)
	}
	ownerB := newCustomer(t, "owner-b")
	orgB := newOrgFor(t, orgClient(srv, ownerB), "Roots B").GetId()
	tokenB := mintToken(t, srv, ownerB, orgB, "apps:read", "roots:write")
	if code, _ := rest(t, srv, "POST", path, tokenB, v3); code != 404 {
		t.Errorf("another org pushing a root = %d, want 404", code)
	}
	if code, _ := rest(t, srv, "GET", path+"/latest", tokenB, nil); code != 404 {
		t.Errorf("another org reading the root = %d, want 404", code)
	}
}

// tamper flips one byte of an envelope's payload, keeping its signatures.
func tamper(t *testing.T, raw json.RawMessage) json.RawMessage {
	t.Helper()
	env, err := signing.ParseEnvelope(raw, signing.MaxContentEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := env.PayloadBytes()
	p[len(p)/2] ^= 1
	env.Payload = base64.StdEncoding.EncodeToString(p)
	b, _ := env.Marshal()
	return b
}
