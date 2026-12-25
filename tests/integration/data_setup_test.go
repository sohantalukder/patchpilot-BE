//go:build integration

package integration

import (
	"bytes"
	"crypto/ecdsa"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// homeKeys is the test schema: a banner text, an item count and a theme.
const homeKeys = `[
 {"key":"banner.text","type":"string","default":"Welcome","maxLength":40},
 {"key":"maxItems","type":"int","default":5,"min":1,"max":10},
 {"key":"theme","type":"string","default":"light","enum":["light","dark"]}
]`

// testFlags is one flag with a 50/50 split, in the data protocol form.
const testFlags = `[{"key":"newCheckout","variants":{"off":{"type":"bool","value":false},"on":{"type":"bool","value":true}},
 "default":"off","seed":"checkout-seed-0001","rules":[{"conditions":[],"split":[{"variant":"off","basisPoints":5000},{"variant":"on","basisPoints":5000}]}]}]`

// dataApp is an app with a pushed root, a data token and schema home@1.
func dataApp(t *testing.T, srv *httptest.Server, owner person, org string, keys trust) *shipped {
	t.Helper()
	app := newApp(t, srv, owner, org, slugFor("data")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "roots:write", "deployments:write", "data:read", "data:write")
	pushFirstRoot(t, srv, token, app, keys)
	s := &shipped{org: org, app: app, token: token, keys: keys}
	if code, b := createSchema(t, srv, s, "home", 1, homeKeys); code != 201 {
		t.Fatalf("create schema = %d %v", code, b)
	}
	return s
}

func dataClient(srv *httptest.Server, p person) customerv1connect.DataClient {
	return customerv1connect.NewDataClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

func createSchema(t *testing.T, srv *httptest.Server, s *shipped, name string, major int, keys string) (int, map[string]any) {
	t.Helper()
	return rest(t, srv, "POST", "/v1/apps/"+s.app+"/data/schemas", s.token, map[string]any{"name": name, "major": major, "keys": json.RawMessage(keys)})
}

// draftData drafts a revision of home@1 for Android.
func draftData(t *testing.T, srv *httptest.Server, s *shipped, values string, extra map[string]any) (int, map[string]any) {
	t.Helper()
	body := map[string]any{"platform": "android", "schema": map[string]any{"name": "home", "major": 1}, "values": json.RawMessage(values)}
	for k, v := range extra {
		body[k] = v
	}
	return rest(t, srv, "POST", "/v1/apps/"+s.app+"/data/revisions", s.token, body)
}

func revisionPath(s *shipped, number int) string {
	return "/v1/apps/" + s.app + "/data/revisions/" + strconv.Itoa(number)
}

func signData(t *testing.T, srv *httptest.Server, s *shipped, number int, payload []byte, signers ...*ecdsa.PrivateKey) (int, map[string]any) {
	t.Helper()
	return rest(t, srv, "POST", revisionPath(s, number)+"/signature", s.token, envelope(t, signing.DataType, payload, signers...))
}

// signedData drafts and signs a revision and returns its number and manifest bytes.
func signedData(t *testing.T, srv *httptest.Server, s *shipped, values string, extra map[string]any) (int, []byte) {
	t.Helper()
	code, d := draftData(t, srv, s, values, extra)
	if code != 201 {
		t.Fatalf("draft data = %d %v", code, d)
	}
	number, payload := int(d["number"].(float64)), payloadOf(t, d)
	if code, b := signData(t, srv, s, number, payload, s.keys.content); code != 200 || b["status"] != "signed" {
		t.Fatalf("sign data = %d %v", code, b)
	}
	return number, payload
}

// dataResource uploads one resource and returns the artifact once the worker decided.
func dataResource(t *testing.T, srv *httptest.Server, s *shipped, fileName, contentType string, data []byte) map[string]any {
	t.Helper()
	code, in := rest(t, srv, "POST", "/v1/apps/"+s.app+"/data/resources", s.token,
		map[string]any{"fileName": fileName, "contentType": contentType, "sha256": sha256Hex(data), "sizeBytes": len(data)})
	if code != 200 || in["upload"] == nil {
		t.Fatalf("resource intent = %d %v", code, in)
	}
	if code := put(t, in["upload"].(map[string]any), data); code != 200 {
		t.Fatalf("PUT = %d", code)
	}
	id := in["artifact"].(map[string]any)["id"].(string)
	if code, a := rest(t, srv, "POST", "/v1/apps/"+s.app+"/data/resources/"+id+"/complete", s.token, nil); code != 200 {
		t.Fatalf("complete = %d %v", code, a)
	}
	return waitFor(t, srv, s.token, s.app, id, func(status string) bool { return status != "verifying" })
}

func createDataDeployment(t *testing.T, srv *httptest.Server, s *shipped, number int, channel string, maxBP int) map[string]any {
	t.Helper()
	code, d := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", s.token, map[string]any{"revisionNumber": number, "channel": channel, "maxBasisPoints": maxBP})
	if code != 201 {
		t.Fatalf("create data deployment = %d %v", code, d)
	}
	return d
}

func publishData(t *testing.T, srv *httptest.Server, s *shipped, dep, step string, payload []byte, signers ...*ecdsa.PrivateKey) (int, map[string]any) {
	t.Helper()
	return rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+dep+"/steps/"+step+"/signature", s.token, envelope(t, signing.DataDeployType, payload, signers...))
}

func dataRollout(t *testing.T, srv *httptest.Server, s *shipped, dep string, bp int) map[string]any {
	t.Helper()
	step, payload := prepare(t, srv, s, dep, map[string]any{"action": "activate", "basisPoints": bp})
	code, b := publishData(t, srv, s, dep, step, payload, s.keys.deploy)
	if code != 200 {
		t.Fatalf("publish data %d bp = %d %v", bp, code, b)
	}
	return b
}

func dataCheckBody(s *shipped, channel, installation string, generation int64) map[string]any {
	return map[string]any{"protocol": 1, "organizationId": s.org, "appId": s.app, "platform": "android", "channel": channel,
		"schema": map[string]any{"name": "home", "major": 1}, "installationId": installation, "generation": generation, "rootVersion": 1}
}

func dataCheck(t *testing.T, srv *httptest.Server, body map[string]any) (int, map[string]any, http.Header) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := srv.Client().Post(srv.URL+"/v1/data/check", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out, res.Header
}

// dataDeviceVerify does what the data SDKs do with data_available: verify
// both envelopes against the app's root with the slice-1 verifier, bind them
// to this device and download every resource and check its bytes.
func dataDeviceVerify(t *testing.T, s *shipped, answer map[string]any, channel string, stored int64) (*signing.DataDeployment, *signing.DataManifest) {
	t.Helper()
	root, err := signing.ParseRoot(rootPayload(t, s.app, 1, yearFromNow(), s.keys))
	if err != nil {
		t.Fatal(err)
	}
	envOf := func(v any, limit int) *signing.Envelope {
		b, _ := json.Marshal(v)
		e, err := signing.ParseEnvelope(b, limit)
		if err != nil {
			t.Fatalf("answer envelope: %v", err)
		}
		return e
	}
	dep, err := signing.VerifyDataDeployment(root, envOf(answer["deployment"], signing.MaxDataDeployEnvelope), time.Now())
	if err != nil {
		t.Fatalf("data deployment does not verify: %v", err)
	}
	dataEnv := envOf(answer["data"], signing.MaxDataEnvelope)
	m, err := signing.VerifyData(root, dataEnv, time.Now())
	if err != nil {
		t.Fatalf("data does not verify: %v", err)
	}
	payload, _ := dataEnv.PayloadBytes()
	schema := signing.SchemaRef{Name: "home", Major: 1}
	if err := dep.CheckDevice(s.app, "android", schema, channel, stored, payload); err != nil {
		t.Fatalf("device check: %v", err)
	}
	if err := m.CheckTarget(s.app, "android", schema); err != nil {
		t.Fatal(err)
	}
	resources, _ := answer["resources"].([]any)
	if len(resources) != len(m.Resources) {
		t.Fatalf("%d resource URLs for %d resources", len(resources), len(m.Resources))
	}
	for _, raw := range resources {
		dl := raw.(map[string]any)
		res, err := http.Get(dl["url"].(string))
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		for _, r := range m.Resources {
			if r.Path == dl["path"] {
				if err := r.CheckBytes(data); err != nil {
					t.Fatalf("resource %s: %v", r.Path, err)
				}
			}
		}
	}
	return dep, m
}

func testFlagsJSON() json.RawMessage { return json.RawMessage(testFlags) }

// with returns a copy of body with key set to v.
func with(body map[string]any, key string, v any) map[string]any {
	out := map[string]any{}
	for k, x := range body {
		out[k] = x
	}
	out[key] = v
	return out
}

func withSchema(body map[string]any, name string, major int) map[string]any {
	return with(body, "schema", map[string]any{"name": name, "major": major})
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func timeNow() time.Time { return time.Now() }
