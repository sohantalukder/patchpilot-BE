//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/delivery"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/signing"
	transport "github.com/sohantalukder/patchpilot/internal/transport/delivery"
)

// deliveryServer serves the real delivery surface as pp_delivery_api with
// the read-only delivery storage identity and Valkey rate limits.
func deliveryServer(t *testing.T) *httptest.Server {
	t.Helper()
	return deliveryServerWith(t, nil)
}

// deliveryServerWith serves delivery with a country lookup for event batches.
func deliveryServerWith(t *testing.T, countries transport.CountryLookup) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := pool(t, deliveryURL)
	sink := testSink(t, deliveryURL, "delivery-api")
	log = slog.New(opslog.Tee(log.Handler(), sink, httpx.RequestID))
	r := httpx.NewRouter(log, sink)
	transport.Mount(r, transport.Deps{Health: httpx.Health{Log: log, Ready: p}, Checks: delivery.NewService(p, testStore(t, "pp-delivery-api"), log),
		Limits: ratelimit.Fallback{Primary: testLimits(t), Local: ratelimit.NewLocal()}, Countries: countries})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

func deploymentClient(srv *httptest.Server, p person) customerv1connect.DeploymentsClient {
	return customerv1connect.NewDeploymentsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

// shipped is an app with a root, a runtime and a signed update.
type shipped struct {
	org, app, token, runtime, update string
	keys                             trust
	content                          []byte // the signed manifest bytes
	files                            map[string][]byte
}

// shipApp makes an app with a pushed root, a registered Android runtime and
// one signed update whose data schema range ends at schemaTo.
func shipApp(t *testing.T, srv *httptest.Server, owner person, org string, keys trust, schemaTo int) *shipped {
	t.Helper()
	app := newApp(t, srv, owner, org, slugFor("dep")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "releases:write", "artifacts:write", "roots:write", "updates:write", "deployments:write")
	pushFirstRoot(t, srv, token, app, keys)
	s := &shipped{org: org, app: app, token: token, runtime: registerRuntime(t, srv, token, app), keys: keys}
	s.update, s.content, s.files = signedUpdate(t, srv, s, "v1", schemaTo)
	return s
}

// signedUpdate uploads a bundle and an asset, drafts and signs an update.
func signedUpdate(t *testing.T, srv *httptest.Server, s *shipped, label string, schemaTo int) (string, []byte, map[string][]byte) {
	t.Helper()
	files := map[string][]byte{"index.android.bundle": hermesFile("bundle " + label + uuid.NewString()), "assets/strings.json": []byte(`{"v":"` + label + `"}`)}
	bundle := verifiedArtifact(t, srv, s.token, s.app, "hermes_bundle", files["index.android.bundle"])
	asset := verifiedArtifact(t, srv, s.token, s.app, "asset", files["assets/strings.json"])
	body := draftBody(s.runtime, file("index.android.bundle", bundle), file("assets/strings.json", asset))
	body["dataSchemaTo"] = schemaTo
	code, d := rest(t, srv, "POST", "/v1/apps/"+s.app+"/updates", s.token, body)
	if code != 201 {
		t.Fatalf("draft = %d %v", code, d)
	}
	payload := payloadOf(t, d)
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/updates/"+d["id"].(string)+"/signature", s.token, envelope(t, signing.ContentType, payload, s.keys.content)); code != 200 {
		t.Fatalf("sign update = %d %v", code, b)
	}
	return d["id"].(string), payload, files
}

// createDeployment requests a deployment over REST and returns its answer.
func createDeployment(t *testing.T, srv *httptest.Server, s *shipped, update, channel string, maxBP int) map[string]any {
	t.Helper()
	code, d := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", s.token, map[string]any{"updateId": update, "channel": channel, "maxBasisPoints": maxBP})
	if code != 201 {
		t.Fatalf("create deployment = %d %v", code, d)
	}
	return d
}

// prepare asks for the next step and returns its ID and payload.
func prepare(t *testing.T, srv *httptest.Server, s *shipped, dep string, body map[string]any) (string, []byte) {
	t.Helper()
	code, st := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+dep+"/steps", s.token, body)
	if code != 201 {
		t.Fatalf("prepare step = %d %v", code, st)
	}
	p, err := base64.StdEncoding.DecodeString(st["payload"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return st["id"].(string), p
}

// publish signs a prepared step with signers and submits it.
func publish(t *testing.T, srv *httptest.Server, s *shipped, dep, step string, payload []byte, signers ...*ecdsa.PrivateKey) (int, map[string]any) {
	t.Helper()
	return rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+dep+"/steps/"+step+"/signature", s.token, envelope(t, signing.DeploymentType, payload, signers...))
}

// rollout prepares and publishes an activation at bp with the deployment key.
func rollout(t *testing.T, srv *httptest.Server, s *shipped, dep string, bp int) map[string]any {
	t.Helper()
	step, payload := prepare(t, srv, s, dep, map[string]any{"action": "activate", "basisPoints": bp})
	code, b := publish(t, srv, s, dep, step, payload, s.keys.deploy)
	if code != 200 {
		t.Fatalf("publish %d bp = %d %v", bp, code, b)
	}
	return b
}

// approve decides a deployment as approver through the dashboard RPC.
func approve(t *testing.T, srv *httptest.Server, approver person, s *shipped, dep map[string]any) {
	t.Helper()
	_, err := deploymentClient(srv, approver).DecideDeployment(context.Background(), req(&customerv1.DecideDeploymentRequest{
		OrganizationId: s.org, AppId: s.app, DeploymentId: dep["id"].(string), ApprovalDigest: dep["approvalDigest"].(string), Approve: true}))
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
}

// checkBody is a device check for s's Android runtime on channel.
func checkBody(s *shipped, channel, installation string, generation int64) map[string]any {
	return map[string]any{"protocol": 1, "organizationId": s.org, "appId": s.app, "platform": "android", "runtimeId": s.runtime,
		"channel": channel, "installationId": installation, "generation": generation, "rootVersion": 1}
}

// check posts a device check and decodes the answer.
func check(t *testing.T, srv *httptest.Server, body map[string]any) (int, map[string]any, http.Header) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := srv.Client().Post(srv.URL+"/v1/check", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out, res.Header
}

// deviceVerify does what the SDK will do with update_available (P6): verify
// the deployment and content against the app's root, bind them to this
// device, and download every artifact and check its bytes.
func deviceVerify(t *testing.T, s *shipped, answer map[string]any, channel string, stored int64) *signing.Deployment {
	t.Helper()
	root, err := signing.ParseRoot(rootPayload(t, s.app, 1, yearFromNow(), s.keys))
	if err != nil {
		t.Fatal(err)
	}
	envOf := func(v any) *signing.Envelope {
		b, _ := json.Marshal(v)
		e, err := signing.ParseEnvelope(b, signing.MaxContentEnvelope)
		if err != nil {
			t.Fatalf("answer envelope: %v", err)
		}
		return e
	}
	dep, err := signing.VerifyDeployment(root, envOf(answer["deployment"]), time.Now())
	if err != nil {
		t.Fatalf("deployment does not verify: %v", err)
	}
	contentEnv := envOf(answer["content"])
	m, err := signing.VerifyContent(root, contentEnv, time.Now())
	if err != nil {
		t.Fatalf("content does not verify: %v", err)
	}
	contentBytes, _ := contentEnv.PayloadBytes()
	if err := dep.CheckDevice(s.app, "android", s.runtime, channel, stored, contentBytes); err != nil {
		t.Fatalf("device check: %v", err)
	}
	if err := m.CheckTarget(s.app, "android", s.runtime); err != nil {
		t.Fatal(err)
	}
	downloads := answer["downloads"].([]any)
	if len(downloads) != len(m.Artifacts) {
		t.Fatalf("%d downloads for %d artifacts", len(downloads), len(m.Artifacts))
	}
	for _, raw := range downloads {
		dl := raw.(map[string]any)
		res, err := http.Get(dl["url"].(string))
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		for _, a := range m.Artifacts {
			if a.Path == dl["path"] {
				if err := a.CheckBytes(data); err != nil {
					t.Fatalf("download %s: %v", a.Path, err)
				}
			}
		}
	}
	return dep
}
