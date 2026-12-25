//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

func TestUpdateDraftAndSign(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	startWorker(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Updates").GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	app := newApp(t, srv, owner, org, slugFor("upd")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "releases:write", "artifacts:write", "roots:write", "updates:write")
	runtime := registerRuntime(t, srv, token, app)
	bundleBytes, assetBytes := hermesFile("signed bundle"), []byte(`{"title":"hello"}`)
	bundle := verifiedArtifact(t, srv, token, app, "hermes_bundle", bundleBytes)
	asset := verifiedArtifact(t, srv, token, app, "asset", assetBytes)
	keys := newTrust(t)
	base := "/v1/apps/" + app + "/updates"
	body := draftBody(runtime, file("index.android.bundle", bundle), file("assets/strings.json", asset))

	if code, v := rest(t, srv, "POST", base+"/validate", token, body); code != 200 || v["entry"] != "index.android.bundle" || v["artifactCount"] != float64(2) {
		t.Fatalf("validate = %d %v", code, v)
	}
	code, draft := rest(t, srv, "POST", base, token, body)
	if code != 201 || draft["status"] != "draft" {
		t.Fatalf("draft = %d %v", code, draft)
	}
	id := draft["id"].(string)
	payload := payloadOf(t, draft)
	m, err := signing.ParseManifest(payload)
	if err != nil {
		t.Fatal(err)
	}
	if m.UpdateID != id || m.AppID != app || m.RuntimeID != runtime || m.Entry != "index.android.bundle" || len(m.Artifacts) != 2 {
		t.Fatalf("manifest = %+v", m)
	}
	for _, a := range m.Artifacts {
		data := map[string][]byte{"index.android.bundle": bundleBytes, "assets/strings.json": assetBytes}[a.Path]
		if err := a.CheckBytes(data); err != nil {
			t.Fatalf("manifest entry does not match the uploaded bytes: %v", err)
		}
	}

	// No root yet: the signature can't be checked.
	signed := envelope(t, signing.ContentType, payload, keys.content)
	if code, b := rest(t, srv, "POST", base+"/"+id+"/signature", token, signed); code != 409 || b["code"] != "no_root" {
		t.Fatalf("sign before root = %d %v", code, b)
	}
	pushFirstRoot(t, srv, token, app, keys)
	code, done := rest(t, srv, "POST", base+"/"+id+"/signature", token, signed)
	if code != 200 || done["status"] != "signed" || done["rootVersion"] != float64(1) || done["signerKeyIds"].([]any)[0] != keyID(t, keys.content) {
		t.Fatalf("sign = %d %v", code, done)
	}
	if code, _ := rest(t, srv, "POST", base+"/"+id+"/signature", token, signed); code != 409 {
		t.Fatalf("signing twice = %d, want 409", code)
	}

	// What a device would do: verify the stored envelope against the app's root.
	_, got := rest(t, srv, "GET", base+"/"+id, token, nil)
	envBytes, _ := json.Marshal(got["envelope"])
	env, err := signing.ParseEnvelope(envBytes, signing.MaxContentEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := signing.ParseRoot(rootPayload(t, app, 1, yearFromNow(), keys))
	if m, err := signing.VerifyContent(root, env, time.Now()); err != nil || m.CheckTarget(app, "android", runtime) != nil {
		t.Fatalf("stored envelope does not verify: %v", err)
	}
	files := got["files"].([]any)
	if len(files) != 2 || files[0].(map[string]any)["status"] != "verified" {
		t.Fatalf("files = %v", files)
	}

	// The dashboard: any member reads updates; another organization sees nothing.
	res, err := appClient(srv, viewer).GetUpdate(ctx, req(&customerv1.GetUpdateRequest{OrganizationId: org, AppId: app, UpdateId: id}))
	if err != nil || res.Msg.GetData().GetUpdate().GetStatus() != customerv1.UpdateStatus_UPDATE_STATUS_SIGNED || len(res.Msg.GetData().GetFiles()) != 2 {
		t.Fatalf("GetUpdate RPC = %v, %v", res, err)
	}
	list, err := appClient(srv, viewer).ListUpdates(ctx, req(&customerv1.ListUpdatesRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(list.Msg.GetData().GetUpdates()) != 1 || list.Msg.GetData().GetUpdates()[0].GetRootVersion() != 1 {
		t.Fatalf("ListUpdates RPC = %v, %v", list, err)
	}
	stranger := newCustomer(t, "stranger")
	newOrgFor(t, orgClient(srv, stranger), "Elsewhere")
	if _, err := appClient(srv, stranger).GetUpdate(ctx, req(&customerv1.GetUpdateRequest{OrganizationId: org, AppId: app, UpdateId: id})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("stranger GetUpdate = %v, want NotFound", err)
	}

	actions := auditActions(t, uuid.MustParse(org), uuid.MustParse(id))
	for _, want := range []string{"update.draft", "update.sign"} {
		if !strings.Contains(actions, want) {
			t.Errorf("audit %q lacks %s", actions, want)
		}
	}
}

func TestUpdateDraftRejections(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Draft rules").GetId()
	app := newApp(t, srv, owner, org, slugFor("drf")).GetId()
	other := newApp(t, srv, owner, org, slugFor("oth")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "releases:write", "artifacts:write", "updates:write")
	runtime := registerRuntime(t, srv, token, app)
	otherRuntime := registerRuntime(t, srv, token, other)
	bundle := verifiedArtifact(t, srv, token, app, "hermes_bundle", hermesFile("drafts"))
	bundle2 := verifiedArtifact(t, srv, token, app, "hermes_bundle", hermesFile("second bundle"))
	asset := verifiedArtifact(t, srv, token, app, "asset", []byte("asset one"))
	otherAppAsset := verifiedArtifact(t, srv, token, other, "asset", []byte("other app asset"))
	_, open := intent(t, srv, token, app, "asset", []byte("never uploaded"))
	unverified := open["artifact"].(map[string]any)["id"].(string)
	var iosRuntime string
	if code, b := rest(t, srv, "POST", "/v1/apps/"+app+"/releases", token, release("ios", "1.0.0", "1", inputs("ios"))); code == 201 {
		iosRuntime = b["release"].(map[string]any)["runtimeId"].(string)
	}
	many := []map[string]any{file("index.android.bundle", bundle)}
	for i := range 2000 {
		many = append(many, file(fmt.Sprintf("a/%d.json", i), asset))
	}
	withFormat := draftBody(runtime, file("index.android.bundle", bundle))
	withFormat["format"] = "apk-v1"

	cases := []struct {
		name, want string
		body       map[string]any
	}{
		{"unsupported format", "format must be", withFormat},
		{"another app's runtime", "not a android runtime", draftBody(otherRuntime, file("index.android.bundle", bundle))},
		{"an iOS runtime for android", "not a android runtime", draftBody(iosRuntime, file("index.android.bundle", bundle))},
		{"another app's artifact", "not an artifact of this app", draftBody(runtime, file("index.android.bundle", bundle), file("x.json", otherAppAsset))},
		{"unverified artifact", "not verified", draftBody(runtime, file("index.android.bundle", bundle), file("x.json", unverified))},
		{"no bundle", "exactly one hermes_bundle", draftBody(runtime, file("x.json", asset))},
		{"two bundles", "exactly one hermes_bundle", draftBody(runtime, file("a.bundle", bundle), file("b.bundle", bundle2))},
		{"path traversal", "path", draftBody(runtime, file("index.android.bundle", bundle), file("../escape.json", asset))},
		{"absolute path", "path", draftBody(runtime, file("index.android.bundle", bundle), file("/etc/x.json", asset))},
		{"paths differing only in case", "only in case", draftBody(runtime, file("index.android.bundle", bundle), file("A.json", asset), file("a.json", asset))},
		{"too many files", "1 to 2000 files", draftBody(runtime, many...)},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			code, b := rest(t, srv, "POST", "/v1/apps/"+app+"/updates", token, tt.body)
			if code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), tt.want) {
				t.Fatalf("= %d %v, want 400 %q", code, b, tt.want)
			}
		})
	}
	_, list := rest(t, srv, "GET", "/v1/apps/"+app+"/updates", token, nil)
	if n := len(list["updates"].([]any)); n != 0 {
		t.Fatalf("%d updates stored by refused drafts", n)
	}
}

func TestUpdateSignatureThreats(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner, ownerB := newCustomer(t, "owner"), newCustomer(t, "owner-b")
	org := newOrgFor(t, orgClient(srv, owner), "Threats").GetId()
	orgB := newOrgFor(t, orgClient(srv, ownerB), "Threats B").GetId()
	app := newApp(t, srv, owner, org, slugFor("thr")).GetId()
	appB := newApp(t, srv, ownerB, orgB, slugFor("thb")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "releases:write", "artifacts:write", "roots:write", "updates:write")
	tokenB := mintToken(t, srv, ownerB, orgB, "apps:read", "roots:write", "updates:write")
	keys, keysB := newTrust(t), newTrust(t)
	pushFirstRoot(t, srv, token, app, keys)
	pushFirstRoot(t, srv, tokenB, appB, keysB)
	runtime := registerRuntime(t, srv, token, app)
	bundle := verifiedArtifact(t, srv, token, app, "hermes_bundle", hermesFile("threats"))
	draft := func() (string, []byte) {
		code, d := rest(t, srv, "POST", "/v1/apps/"+app+"/updates", token, draftBody(runtime, file("index.android.bundle", bundle)))
		if code != 201 {
			t.Fatalf("draft = %d %v", code, d)
		}
		return d["id"].(string), payloadOf(t, d)
	}
	id, payload := draft()
	otherID, otherPayload := draft()
	sig := "/v1/apps/" + app + "/updates/" + id + "/signature"

	big := envelope(t, signing.ContentType, payload, keys.content)
	big = append(big[:len(big)-1], []byte(`,"pad":"`+strings.Repeat("x", signing.MaxContentEnvelope)+`"}`)...)
	cases := []struct {
		name, want string
		env        json.RawMessage
	}{
		{"one payload byte altered", "signature", tamper(t, envelope(t, signing.ContentType, payload, keys.content))},
		{"signed by the root key", "threshold", envelope(t, signing.ContentType, payload, keys.root)},
		{"signed by the deployment key", "threshold", envelope(t, signing.ContentType, payload, keys.deploy)},
		{"signed by another tenant's content key", "threshold", envelope(t, signing.ContentType, payload, keysB.content)},
		{"another draft's manifest", "not this update's manifest", envelope(t, signing.ContentType, otherPayload, keys.content)},
		{"root payload type", "payload_type", envelope(t, signing.RootType, payload, keys.content)},
		{"five signatures", "parse", envelope(t, signing.ContentType, payload, keys.content, keys.root, keys.deploy, keysB.content, keysB.root)},
		{"over 1 MiB", "413", big},
		{"a private key instead", "never send private keys", json.RawMessage(`{"pem":"-----BEGIN PRIVATE KEY-----"}`)},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			code, b := rest(t, srv, "POST", sig, token, tt.env)
			if tt.want == "413" { // the platform's body limit answers before the handler
				if code != 413 {
					t.Fatalf("= %d %v, want 413", code, b)
				}
				return
			}
			if code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), tt.want) {
				t.Fatalf("= %d %v, want 400 %q", code, b, tt.want)
			}
		})
	}
	if strings.Count(auditOutcomes(t, uuid.MustParse(org), "update.sign"), "failure") < 6 {
		t.Error("refused signatures are not audited")
	}

	// Another organization can't see or sign this draft, even with a valid signature by its own key.
	if code, _ := rest(t, srv, "POST", sig, tokenB, envelope(t, signing.ContentType, payload, keysB.content)); code != 404 {
		t.Errorf("org B signing org A's draft = %d, want 404", code)
	}
	readOnly := mintToken(t, srv, owner, org, "apps:read")
	if code, _ := rest(t, srv, "POST", sig, readOnly, envelope(t, signing.ContentType, payload, keys.content)); code != 403 {
		t.Errorf("signing without updates:write = %d, want 403", code)
	}

	// The real signature still works after all that, and only for its own draft.
	if code, b := rest(t, srv, "POST", sig, token, envelope(t, signing.ContentType, payload, keys.content)); code != 200 || b["status"] != "signed" {
		t.Fatalf("valid signature = %d %v", code, b)
	}
	if code, _ := rest(t, srv, "GET", "/v1/apps/"+app+"/updates/"+otherID, token, nil); code != 200 {
		t.Fatal("other draft missing")
	}

	// A root that expired since it was uploaded no longer authorizes signatures.
	rotated := newTrust(t)
	shortLived := envelope(t, signing.RootType, rootPayload(t, app, 2, time.Now().Add(2*time.Second), rotated), keys.root, rotated.root)
	if code, b := rest(t, srv, "POST", "/v1/apps/"+app+"/roots", token, shortLived); code != 201 {
		t.Fatalf("short-lived root = %d %v", code, b)
	}
	time.Sleep(3 * time.Second)
	if code, b := rest(t, srv, "POST", "/v1/apps/"+app+"/updates/"+otherID+"/signature", token, envelope(t, signing.ContentType, otherPayload, rotated.content)); code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), "expired") {
		t.Fatalf("sign with an expired root = %d %v", code, b)
	}
}

func TestSigningDatabaseGuards(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Guards").GetId()
	app := newApp(t, srv, owner, org, slugFor("sgd")).GetId()
	other := newApp(t, srv, owner, org, slugFor("sgo")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "releases:write", "artifacts:write", "roots:write", "updates:write")
	keys := newTrust(t)
	pushFirstRoot(t, srv, token, app, keys)
	runtime := registerRuntime(t, srv, token, app)
	bundle := verifiedArtifact(t, srv, token, app, "hermes_bundle", hermesFile("guards"))
	otherAsset := verifiedArtifact(t, srv, token, other, "asset", []byte("other"))
	_, d := rest(t, srv, "POST", "/v1/apps/"+app+"/updates", token, draftBody(runtime, file("index.android.bundle", bundle)))
	id := d["id"].(string)
	_, d2 := rest(t, srv, "POST", "/v1/apps/"+app+"/updates", token, draftBody(runtime, file("index.android.bundle", bundle)))
	draftID := d2["id"].(string)
	rest(t, srv, "POST", "/v1/apps/"+app+"/updates/"+id+"/signature", token, envelope(t, signing.ContentType, payloadOf(t, d), keys.content))
	customers, orgID := pool(t, customerURL), uuid.MustParse(org)

	if err := execInTenant(customers, orgID, "UPDATE updates SET payload = 'x' WHERE id = $1", draftID); sqlState(err) != insufficientPrivilege {
		t.Errorf("rewriting a draft's payload: %v, want 42501", err)
	}
	if err := execInTenant(customers, orgID, "UPDATE updates SET signer_keyids = ARRAY[$2] WHERE id = $1", id, strings.Repeat("0", 64)); sqlState(err) != "23514" {
		t.Errorf("changing a signed update: %v, want 23514", err)
	}
	if err := execInTenant(customers, orgID, "UPDATE app_roots SET expires_at = now() + interval '10 years'"); sqlState(err) != insufficientPrivilege {
		t.Errorf("changing a root: %v, want 42501", err)
	}
	if err := execInTenant(customers, orgID, "DELETE FROM updates WHERE id = $1", draftID); sqlState(err) != insufficientPrivilege {
		t.Errorf("deleting an update: %v, want 42501", err)
	}
	err := execInTenant(customers, orgID, "INSERT INTO update_artifacts (org_id, app_id, update_id, path, artifact_id) VALUES ($1, $2, $3, 'x.json', $4)",
		orgID, app, draftID, otherAsset)
	if sqlState(err) != "23503" {
		t.Errorf("attaching another app's artifact: %v, want 23503", err)
	}
}
