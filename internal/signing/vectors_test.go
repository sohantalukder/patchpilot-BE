package signing

import (
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json/v2"
	"flag"
	"os"
	"strings"
	"testing"
	"time"
)

// The vectors are shared with the Kotlin and Swift verifiers (tests/crosslang).
// Regenerate with: go test ./internal/signing -run TestVectors -update-vectors
const vectorsFile = "../../docs/spec/vectors/update-protocol-v1.json"

var updateVectors = flag.Bool("update-vectors", false, "regenerate "+vectorsFile)

type vectorFile struct {
	Description string            `json:"description"`
	Keys        map[string]string `json:"keys"` // name -> key ID, for readers
	Vectors     []vector          `json:"vectors"`
	Buckets     []bucketVector    `json:"buckets"`
}

// bucketVector pins the rollout bucket function across languages.
type bucketVector struct {
	AppID          string `json:"appId"`
	Channel        string `json:"channel"`
	Seed           string `json:"seed"`
	InstallationID string `json:"installationId"`
	Bucket         int    `json:"bucket"`
}

type vector struct {
	Name string `json:"name"`
	// Layer "crypto" vectors must pass in every language now; "parse"
	// vectors are required of the Kotlin and Swift SDKs from P6.
	Layer       string            `json:"layer"`
	Kind        string            `json:"kind"`
	TrustedRoot *Envelope         `json:"trustedRoot"`
	Document    *Envelope         `json:"document"`
	Now         string            `json:"now"`
	Target      *target           `json:"target,omitempty"`
	Artifacts   map[string]string `json:"artifacts,omitempty"` // path -> base64 bytes the device downloaded
	// Deployment vectors: the device's highest accepted generation and the
	// content payload (base64) it was given with the deployment.
	StoredGeneration int64  `json:"storedGeneration,omitempty"`
	ContentPayload   string `json:"contentPayload,omitempty"`
	Expect           string `json:"expect"`
}

type target struct {
	AppID     string `json:"appId"`
	Platform  string `json:"platform"`
	RuntimeID string `json:"runtimeId"`
	Channel   string `json:"channel,omitempty"`
}

const (
	appA     = "0190a000-0000-7000-8000-00000000000a"
	appB     = "0190a000-0000-7000-8000-00000000000b"
	runtime1 = "0190a000-0000-7000-8000-000000000101"
	update1  = "0190a000-0000-7000-8000-000000000201"
	nowOK    = "2027-06-01T00:00:00Z"
	nowLate  = "2028-06-01T00:00:00Z"
	expires  = "2028-01-01T00:00:00Z"
)

func TestVectors(t *testing.T) {
	if *updateVectors {
		writeVectors(t)
	}
	raw, err := os.ReadFile(vectorsFile)
	if err != nil {
		t.Fatal(err)
	}
	var f vectorFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Vectors) < 40 || len(f.Buckets) < 6 {
		t.Fatalf("only %d vectors and %d buckets", len(f.Vectors), len(f.Buckets))
	}
	for _, b := range f.Buckets {
		if got := Bucket(b.AppID, b.Channel, b.Seed, b.InstallationID); got != b.Bucket {
			t.Errorf("Bucket(%+v) = %d", b, got)
		}
	}
	for _, v := range f.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			if got := Code(runVector(v)); got != v.Expect {
				t.Fatalf("got %s, want %s", got, v.Expect)
			}
		})
	}
}

// runVector is what a device (content) or the server (roots) does with a vector.
func runVector(v vector) error {
	now, _ := time.Parse(time.RFC3339, v.Now)
	doc, err := reparse(v.Document)
	if err != nil {
		return err
	}
	var trusted *Root
	if v.TrustedRoot != nil {
		payload, _ := v.TrustedRoot.PayloadBytes()
		if trusted, err = ParseRoot(payload); err != nil {
			return err
		}
	}
	if v.Kind == "root" {
		_, err := VerifyRoot(trusted, doc, now)
		return err
	}
	if v.Kind == "deployment" {
		d, err := VerifyDeployment(trusted, doc, now)
		if err != nil {
			return err
		}
		content, _ := base64.StdEncoding.DecodeString(v.ContentPayload)
		return d.CheckDevice(v.Target.AppID, v.Target.Platform, v.Target.RuntimeID, v.Target.Channel, v.StoredGeneration, content)
	}
	m, err := VerifyContent(trusted, doc, now)
	if err != nil {
		return err
	}
	if v.Target != nil {
		if err := m.CheckTarget(v.Target.AppID, v.Target.Platform, v.Target.RuntimeID); err != nil {
			return err
		}
	}
	for _, a := range m.Artifacts {
		if b64, ok := v.Artifacts[a.Path]; ok {
			data, _ := base64.StdEncoding.DecodeString(b64)
			if err := a.CheckBytes(data); err != nil {
				return err
			}
		}
	}
	return nil
}

// reparse sends the envelope through the strict parser, as a verifier receives it.
func reparse(e *Envelope) (*Envelope, error) {
	b, err := e.Marshal()
	if err != nil {
		return nil, err
	}
	return ParseEnvelope(b, MaxContentEnvelope)
}

func writeVectors(t *testing.T) {
	t.Helper()
	keys := map[string]*ecdsa.PrivateKey{}
	ids := map[string]string{}
	for _, n := range []string{"rootA", "rootA2", "contentA", "deployA", "rootB", "contentB", "deployB"} {
		k, err := GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		keys[n] = k
		ids[n], _ = KeyID(&k.PublicKey)
	}
	rootDoc := func(app string, version int64, exp string, root, content, deploy string) Root {
		r := Root{Schema: 1, Version: version, AppID: app, ExpiresAt: exp, Keys: map[string]RootKey{}}
		for _, n := range []string{root, content, deploy} {
			pk, _ := PublicKeyBase64(&keys[n].PublicKey)
			r.Keys[ids[n]] = RootKey{Alg: Alg, PublicKey: pk}
		}
		r.Roles = Roles{Root: Role{KeyIDs: []string{ids[root]}, Threshold: 1}, Content: Role{KeyIDs: []string{ids[content]}, Threshold: 1},
			Deployment: DeploymentRole{KeyIDs: []string{ids[deploy]}, Threshold: 1, Channels: []string{"production", "staging"}}}
		return r
	}
	signed := func(typ string, payload []byte, signers ...string) *Envelope {
		e := NewEnvelope(typ, payload)
		for _, n := range signers {
			if err := e.Sign(keys[n]); err != nil {
				t.Fatal(err)
			}
		}
		return e
	}
	rootEnv := func(r Root, signers ...string) *Envelope {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return signed(RootType, b, signers...)
	}
	rootA1 := rootDoc(appA, 1, expires, "rootA", "contentA", "deployA")
	rootA2 := rootDoc(appA, 2, expires, "rootA2", "contentA", "deployA")
	rootB1 := rootDoc(appB, 1, expires, "rootB", "contentB", "deployB")
	trustedA := rootEnv(rootA1, "rootA")
	trustedB := rootEnv(rootB1, "rootB")

	bundle, asset := []byte("\xc6\x1f\xbc\x03\xc1\x03\x19\x1f\x60\x00\x00\x00 bytecode"), []byte(`{"title":"hello"}`)
	art := func(path string, data []byte) Artifact {
		a := Artifact{Path: path, SizeBytes: int64(len(data))}
		a.SHA256 = sha256Hex(data)
		return a
	}
	manifest := Manifest{ManifestVersion: 1, AppID: appA, Platform: "android", RuntimeID: runtime1, UpdateID: update1,
		Format: FormatRNHermesV1, Entry: "index.android.bundle", DataSchema: DataSchema{From: 0, To: 0},
		Artifacts: []Artifact{art("index.android.bundle", bundle), art("assets/strings.json", asset)}, CreatedAt: "2027-05-01T00:00:00Z"}
	good, err := BuildManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	content := func(payload []byte, signers ...string) *Envelope { return signed(ContentType, payload, signers...) }
	tampered := content(good, "contentA")
	p, _ := tampered.PayloadBytes()
	p[len(p)-3] ^= 1 // one byte of the signed payload
	tampered.Payload = base64.StdEncoding.EncodeToString(p)
	badSig := content(good, "contentA")
	sig, _ := base64.StdEncoding.DecodeString(badSig.Signatures[0].Sig)
	sig[len(sig)-1] ^= 1
	badSig.Signatures[0].Sig = base64.StdEncoding.EncodeToString(sig)
	wrongApp := manifest
	wrongApp.AppID = appB
	wrongAppBytes, _ := BuildManifest(wrongApp)
	edit := func(from, to string) []byte { return []byte(strings.Replace(string(good), from, to, 1)) }
	b64 := base64.StdEncoding.EncodeToString
	devFiles := map[string]string{"index.android.bundle": b64(bundle), "assets/strings.json": b64(asset)}
	altered := append([]byte{}, asset...)
	altered[3] ^= 1 // one byte of a downloaded artifact
	targetA := &target{AppID: appA, Platform: "android", RuntimeID: runtime1}
	otherRuntime := &target{AppID: appA, Platform: "android", RuntimeID: "0190a000-0000-7000-8000-000000000102"}
	rootV3 := rootDoc(appA, 3, expires, "rootA2", "contentA", "deployA")
	rootBv2 := rootDoc(appB, 2, expires, "rootB", "contentB", "deployB")
	expiredRoot := rootDoc(appA, 1, "2027-01-01T00:00:00Z", "rootA", "contentA", "deployA")

	f := vectorFile{
		Description: "Update protocol v1 test vectors (ADR-0014). Test keys only; never use them for real signing. " +
			"Each vector: verify document against trustedRoot at now (kind root: as the next root, or the first when trustedRoot is null; " +
			"kind content: then check target and each listed artifact's bytes). expect is ok or the failure class.",
		Keys: ids,
		Vectors: []vector{
			{Name: "root v1 valid", Layer: "crypto", Kind: "root", Document: trustedA, Now: nowOK, Expect: "ok"},
			{Name: "root v1 not self-signed", Layer: "crypto", Kind: "root", Document: rootEnv(rootA1, "contentA"), Now: nowOK, Expect: "threshold"},
			{Name: "root rotation signed by old and new root keys", Layer: "crypto", Kind: "root", TrustedRoot: trustedA, Document: rootEnv(rootA2, "rootA", "rootA2"), Now: nowOK, Expect: "ok"},
			{Name: "root rotation without the old root key", Layer: "crypto", Kind: "root", TrustedRoot: trustedA, Document: rootEnv(rootA2, "rootA2"), Now: nowOK, Expect: "threshold"},
			{Name: "root rotation without the new root key", Layer: "crypto", Kind: "root", TrustedRoot: trustedA, Document: rootEnv(rootA2, "rootA"), Now: nowOK, Expect: "threshold"},
			{Name: "root rotation with one payload byte altered", Layer: "crypto", Kind: "root", TrustedRoot: trustedA, Document: tamperedEnv(t, rootEnv(rootA2, "rootA", "rootA2")), Now: nowOK, Expect: "signature"},
			{Name: "root version skipped", Layer: "crypto", Kind: "root", TrustedRoot: trustedA, Document: rootEnv(rootV3, "rootA", "rootA2"), Now: nowOK, Expect: "version"},
			{Name: "root for another app", Layer: "crypto", Kind: "root", TrustedRoot: trustedA, Document: rootEnv(rootBv2, "rootA", "rootB"), Now: nowOK, Expect: "app"},
			{Name: "root expired", Layer: "crypto", Kind: "root", Document: rootEnv(expiredRoot, "rootA"), Now: nowOK, Expect: "expired"},
			{Name: "root with content payload type", Layer: "crypto", Kind: "root", Document: signed(ContentType, mustJSON(t, rootA1), "rootA"), Now: nowOK, Expect: "payload_type"},
			{Name: "content valid", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: content(good, "contentA"), Now: nowOK, Target: targetA, Artifacts: devFiles, Expect: "ok"},
			{Name: "content one payload byte altered", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: tampered, Now: nowOK, Expect: "signature"},
			{Name: "content signature bit flipped", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: badSig, Now: nowOK, Expect: "signature"},
			{Name: "content signed by the root key", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: content(good, "rootA"), Now: nowOK, Expect: "threshold"},
			{Name: "content signed by the deployment key", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: content(good, "deployA"), Now: nowOK, Expect: "threshold"},
			{Name: "content signed by another tenant's content key", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: content(good, "contentB"), Now: nowOK, Expect: "threshold"},
			{Name: "content verified against another tenant's root", Layer: "crypto", Kind: "content", TrustedRoot: trustedB, Document: content(good, "contentA"), Now: nowOK, Expect: "threshold"},
			{Name: "content with root payload type", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: signed(RootType, good, "contentA"), Now: nowOK, Expect: "payload_type"},
			{Name: "content after the root expired", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: content(good, "contentA"), Now: nowLate, Expect: "expired"},
			{Name: "content for another app signed by this app's key", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: content(wrongAppBytes, "contentA"), Now: nowOK, Expect: "app"},
			{Name: "content for another runtime", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: content(good, "contentA"), Now: nowOK, Target: otherRuntime, Expect: "target"},
			{Name: "downloaded artifact with one byte altered", Layer: "crypto", Kind: "content", TrustedRoot: trustedA, Document: content(good, "contentA"), Now: nowOK, Target: targetA,
				Artifacts: map[string]string{"index.android.bundle": b64(bundle), "assets/strings.json": b64(altered)}, Expect: "digest"},
			{Name: "content duplicate JSON key", Layer: "parse", Kind: "content", TrustedRoot: trustedA, Document: content(edit(`"format":`, `"platform":"ios","format":`), "contentA"), Now: nowOK, Expect: "parse"},
			{Name: "content unknown field", Layer: "parse", Kind: "content", TrustedRoot: trustedA, Document: content(edit(`"format":`, `"exec":"sh","format":`), "contentA"), Now: nowOK, Expect: "parse"},
			{Name: "content trailing data", Layer: "parse", Kind: "content", TrustedRoot: trustedA, Document: content(append(append([]byte{}, good...), []byte(` {}`)...), "contentA"), Now: nowOK, Expect: "parse"},
			{Name: "content path traversal", Layer: "parse", Kind: "content", TrustedRoot: trustedA, Document: content(edit(`"assets/strings.json"`, `"../strings.json"`), "contentA"), Now: nowOK, Expect: "path"},
			{Name: "content absolute path", Layer: "parse", Kind: "content", TrustedRoot: trustedA, Document: content(edit(`"assets/strings.json"`, `"/strings.json"`), "contentA"), Now: nowOK, Expect: "path"},
			{Name: "content backslash path", Layer: "parse", Kind: "content", TrustedRoot: trustedA, Document: content(edit(`"assets/strings.json"`, `"assets\\\\strings.json"`), "contentA"), Now: nowOK, Expect: "path"},
			{Name: "content entry not listed", Layer: "parse", Kind: "content", TrustedRoot: trustedA, Document: content(edit(`"entry":"index.android.bundle"`, `"entry":"main.bundle"`), "contentA"), Now: nowOK, Expect: "parse"},
			{Name: "content non-integer size", Layer: "parse", Kind: "content", TrustedRoot: trustedA, Document: content(edit(`"sizeBytes":`, `"sizeBytes":1.5,"x":`), "contentA"), Now: nowOK, Expect: "parse"},
			{Name: "content unsupported format", Layer: "parse", Kind: "content", TrustedRoot: trustedA, Document: content(edit(FormatRNHermesV1, "apk-v1"), "contentA"), Now: nowOK, Expect: "parse"},
		},
	}
	dep := Deployment{DeploymentVersion: 1, DeploymentID: "0190a000-0000-7000-8000-000000000301", AppID: appA, Platform: "android", RuntimeID: runtime1,
		Channel: "production", Generation: 5, Action: ActionActivate, UpdateID: update1, ContentDigest: sha256Hex(good), RolloutBasisPoints: 2500,
		RolloutSeed: "seed-0190a000-0301", NotBefore: "2027-05-01T00:00:00Z", ExpiresAt: "2027-08-01T00:00:00Z", PolicyVersion: 1, ApprovalDigest: strings.Repeat("d", 64)}
	depEnv := func(change func(*Deployment), signers ...string) *Envelope {
		d := dep
		if change != nil {
			change(&d)
		}
		b, err := BuildDeployment(d)
		if err != nil {
			t.Fatal(err)
		}
		return signed(DeploymentType, b, signers...)
	}
	rawDep := func(edit func(string) string, signers ...string) *Envelope {
		b, _ := BuildDeployment(dep)
		return signed(DeploymentType, []byte(edit(string(b))), signers...)
	}
	prod := &target{AppID: appA, Platform: "android", RuntimeID: runtime1, Channel: "production"}
	goodB64 := b64(good)
	otherContent := b64(wrongAppBytes)
	tamperedDep := depEnv(nil, "deployA")
	pd, _ := tamperedDep.PayloadBytes()
	pd[len(pd)/2] ^= 1
	tamperedDep.Payload = b64(pd)
	dv := func(name, layer, expect string, env *Envelope, tg *target, stored int64, content, now string) vector {
		return vector{Name: name, Layer: layer, Kind: "deployment", TrustedRoot: trustedA, Document: env, Now: now, Target: tg,
			StoredGeneration: stored, ContentPayload: content, Expect: expect}
	}
	f.Vectors = append(f.Vectors,
		dv("deployment valid", "crypto", "ok", depEnv(nil, "deployA"), prod, 4, goodB64, nowOK),
		dv("deployment withdraw valid", "crypto", "ok", depEnv(func(d *Deployment) { d.Action, d.RolloutBasisPoints = ActionWithdraw, 10000 }, "deployA"), prod, 4, goodB64, nowOK),
		dv("deployment one payload byte altered", "crypto", "signature", tamperedDep, prod, 4, goodB64, nowOK),
		dv("deployment signed by the content key", "crypto", "threshold", depEnv(nil, "contentA"), prod, 4, goodB64, nowOK),
		dv("deployment signed by another tenant's deployment key", "crypto", "threshold", depEnv(nil, "deployB"), prod, 4, goodB64, nowOK),
		dv("deployment on a channel the root does not delegate", "crypto", "scope", depEnv(func(d *Deployment) { d.Channel = "beta" }, "deployA"), prod, 4, goodB64, nowOK),
		dv("deployment for another app", "crypto", "app", depEnv(func(d *Deployment) { d.AppID = appB }, "deployA"), prod, 4, goodB64, nowOK),
		dv("deployment expired", "crypto", "expired", depEnv(nil, "deployA"), prod, 4, goodB64, "2027-09-01T00:00:00Z"),
		dv("deployment not yet valid", "crypto", "expired", depEnv(func(d *Deployment) { d.NotBefore = "2027-07-01T00:00:00Z" }, "deployA"), prod, 4, goodB64, nowOK),
		dv("deployment within clock skew of notBefore", "crypto", "ok", depEnv(func(d *Deployment) { d.NotBefore = "2027-06-01T00:04:00Z" }, "deployA"), prod, 4, goodB64, nowOK),
		dv("deployment replayed at the stored generation", "crypto", "generation", depEnv(nil, "deployA"), prod, 5, goodB64, nowOK),
		dv("deployment older than the stored generation", "crypto", "generation", depEnv(nil, "deployA"), prod, 9, goodB64, nowOK),
		dv("deployment for another runtime", "crypto", "target", depEnv(nil, "deployA"), &target{AppID: appA, Platform: "android", RuntimeID: "0190a000-0000-7000-8000-000000000102", Channel: "production"}, 4, goodB64, nowOK),
		dv("deployment for another channel", "crypto", "target", depEnv(nil, "deployA"), &target{AppID: appA, Platform: "android", RuntimeID: runtime1, Channel: "staging"}, 4, goodB64, nowOK),
		dv("deployment naming other content", "crypto", "digest", depEnv(nil, "deployA"), prod, 4, otherContent, nowOK),
		dv("deployment partial withdrawal", "parse", "parse", rawDep(func(p string) string {
			return strings.Replace(strings.Replace(p, `"action":"activate"`, `"action":"withdraw"`, 1), `"rolloutBasisPoints":2500`, `"rolloutBasisPoints":5000`, 1)
		}, "deployA"), prod, 4, goodB64, nowOK),
		dv("deployment generation zero", "parse", "parse", rawDep(func(p string) string { return strings.Replace(p, `"generation":5`, `"generation":0`, 1) }, "deployA"), prod, 0, goodB64, nowOK),
		dv("deployment rollout above 100%", "parse", "parse", rawDep(func(p string) string {
			return strings.Replace(p, `"rolloutBasisPoints":2500`, `"rolloutBasisPoints":10001`, 1)
		}, "deployA"), prod, 4, goodB64, nowOK),
	)
	for _, in := range [][4]string{
		{appA, "production", "seed-0190a000-0301", "install-0001"},
		{appA, "production", "seed-0190a000-0301", "install-0002"},
		{appA, "staging", "seed-0190a000-0301", "install-0001"},
		{appB, "production", "seed-0190a000-0301", "install-0001"},
		{appA, "production", "another-seed-000000", "install-0001"},
		{appA, "production", "seed-0190a000-0301", "ünïcode-installation-✓"},
		{appA, "prod", "uction" + "seed-0190a000-03", "install-0001"}, // length prefixes keep "prod"+"uction..." apart from "production"+"..."
	} {
		f.Buckets = append(f.Buckets, bucketVector{AppID: in[0], Channel: in[1], Seed: in[2], InstallationID: in[3], Bucket: Bucket(in[0], in[1], in[2], in[3])})
	}
	f.Vectors = append(f.Vectors, vector{Name: "content with five signatures", Layer: "parse", Kind: "content", TrustedRoot: trustedA,
		Document: content(good, "contentA", "rootA", "deployA", "contentB", "rootB"), Now: nowOK, Expect: "parse"})
	out, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vectorsFile, append(out, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// tamperedEnv flips one byte in the middle of an envelope's payload.
func tamperedEnv(t *testing.T, e *Envelope) *Envelope {
	t.Helper()
	p, _ := e.PayloadBytes()
	p[len(p)/2] ^= 1
	e.Payload = base64.StdEncoding.EncodeToString(p)
	return e
}
