package signing

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestKeyPEMRoundTrip(t *testing.T) {
	k, _ := GenerateKey()
	priv, _ := EncodePrivateKeyPEM(k)
	pubPEM, _ := EncodePublicKeyPEM(&k.PublicKey)
	back, err := ParsePrivateKeyPEM(priv)
	if err != nil || !back.Equal(k) {
		t.Fatalf("private key round trip: %v", err)
	}
	for _, b := range [][]byte{priv, pubPEM} {
		pub, err := ParsePublicKeyPEM(b)
		if err != nil || !pub.Equal(&k.PublicKey) {
			t.Fatalf("public key from PEM: %v", err)
		}
	}
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&p384.PublicKey)
	if _, err := ParsePublicKey(base64.StdEncoding.EncodeToString(der)); !errors.Is(err, ErrParse) {
		t.Fatalf("P-384 key accepted: %v", err)
	}
}

func testRoot(t *testing.T) (Root, map[string]*ecdsa.PrivateKey) {
	t.Helper()
	keys := map[string]*ecdsa.PrivateKey{}
	r := Root{Schema: 1, Version: 1, AppID: "0190a000-0000-7000-8000-00000000000a", ExpiresAt: "2030-01-01T00:00:00Z", Keys: map[string]RootKey{}}
	ids := map[string]string{}
	for _, n := range []string{"root", "content", "deploy"} {
		k, _ := GenerateKey()
		keys[n] = k
		ids[n], _ = KeyID(&k.PublicKey)
		pk, _ := PublicKeyBase64(&k.PublicKey)
		r.Keys[ids[n]] = RootKey{Alg: Alg, PublicKey: pk}
	}
	r.Roles = Roles{Root: Role{KeyIDs: []string{ids["root"]}, Threshold: 1}, Content: Role{KeyIDs: []string{ids["content"]}, Threshold: 1},
		Deployment: DeploymentRole{KeyIDs: []string{ids["deploy"]}, Threshold: 1, Channels: []string{"production"}}}
	return r, keys
}

func TestParseRootRejects(t *testing.T) {
	base, _ := testRoot(t)
	rootID, contentID := base.Roles.Root.KeyIDs[0], base.Roles.Content.KeyIDs[0]
	tests := map[string]func(r *Root){
		"schema 2":              func(r *Root) { r.Schema = 2 },
		"version 0":             func(r *Root) { r.Version = 0 },
		"uppercase app id":      func(r *Root) { r.AppID = strings.ToUpper(r.AppID) },
		"fractional time":       func(r *Root) { r.ExpiresAt = "2030-01-01T00:00:00.5Z" },
		"offset time":           func(r *Root) { r.ExpiresAt = "2030-01-01T00:00:00+06:00" },
		"threshold above keys":  func(r *Root) { r.Roles.Content.Threshold = 2 },
		"threshold zero":        func(r *Root) { r.Roles.Root.Threshold = 0 },
		"unknown key in role":   func(r *Root) { r.Roles.Content.KeyIDs = []string{strings.Repeat("0", 64)} },
		"repeated key in role":  func(r *Root) { r.Roles.Content.KeyIDs = []string{contentID, contentID} },
		"root key also content": func(r *Root) { r.Roles.Content.KeyIDs = append(r.Roles.Content.KeyIDs, rootID) },
		"no channels":           func(r *Root) { r.Roles.Deployment.Channels = nil },
		"bad channel":           func(r *Root) { r.Roles.Deployment.Channels = []string{"Prod"} },
		"wrong alg":             func(r *Root) { k := r.Keys[rootID]; k.Alg = "ed25519"; r.Keys[rootID] = k },
		"key ID not of the key": func(r *Root) {
			k := r.Keys[rootID]
			delete(r.Keys, rootID)
			r.Keys[strings.Repeat("a", 64)] = k
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			r, _ := testRoot(t)
			_ = base
			mutate(&r)
			b, _ := json.Marshal(r)
			if _, err := ParseRoot(b); !errors.Is(err, ErrParse) {
				t.Fatalf("ParseRoot err = %v, want parse", err)
			}
		})
	}
}

func TestSignReplacesOwnSignatureAndRoundTrips(t *testing.T) {
	r, keys := testRoot(t)
	b, _ := json.Marshal(r)
	e := NewEnvelope(RootType, b)
	_ = e.Sign(keys["root"])
	_ = e.Sign(keys["root"])
	if len(e.Signatures) != 1 {
		t.Fatalf("%d signatures after signing twice with one key", len(e.Signatures))
	}
	raw, _ := e.Marshal()
	back, err := ParseEnvelope(raw, MaxRootEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRoot(nil, back, time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("VerifyRoot: %v", err)
	}
	if _, err := ParseEnvelope(raw, len(raw)-1); !errors.Is(err, ErrParse) {
		t.Fatal("oversize envelope accepted")
	}
}

func TestCheckPath(t *testing.T) {
	for _, ok := range []string{"index.android.bundle", "assets/img/logo@2x.png", "a/b/c.json", "café.json"} {
		if err := CheckPath(ok); err != nil {
			t.Errorf("CheckPath(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "/abs", "a//b", "a/./b", "../up", "a/..", "a\\b", "tab\there", "café.json", "\xff", strings.Repeat("a", MaxPathBytes+1)} {
		if err := CheckPath(bad); !errors.Is(err, ErrPath) {
			t.Errorf("CheckPath(%q) = %v, want path", bad, err)
		}
	}
}

func TestBuildManifestIsCanonical(t *testing.T) {
	m := Manifest{ManifestVersion: 1, AppID: "0190a000-0000-7000-8000-00000000000a", Platform: "ios", RuntimeID: "0190a000-0000-7000-8000-000000000101",
		UpdateID: "0190a000-0000-7000-8000-000000000201", Format: FormatRNHermesV1, Entry: "main.jsbundle", CreatedAt: "2027-01-01T00:00:00Z",
		Artifacts: []Artifact{{Path: "main.jsbundle", SHA256: strings.Repeat("a", 64), SizeBytes: 3}, {Path: "assets/a.png", SHA256: strings.Repeat("b", 64), SizeBytes: 4}}}
	a, err := BuildManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	m.Artifacts[0], m.Artifacts[1] = m.Artifacts[1], m.Artifacts[0]
	b, _ := BuildManifest(m)
	if string(a) != string(b) || !strings.Contains(string(a), `"artifacts":[{"path":"assets/a.png"`) {
		t.Fatalf("manifest bytes depend on input order:\n%s\n%s", a, b)
	}
	m.Artifacts = append(m.Artifacts, Artifact{Path: "ASSETS/A.png", SHA256: strings.Repeat("c", 64), SizeBytes: 1})
	if _, err := BuildManifest(m); !errors.Is(err, ErrPath) {
		t.Fatalf("case-only duplicate path accepted: %v", err)
	}
}
