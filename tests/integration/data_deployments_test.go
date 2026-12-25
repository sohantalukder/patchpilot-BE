//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// TestDataDeploymentRolloutAndCheck walks a data deployment through ADR-0028
// §6 and §7: a 50% rollout answered by /v1/data/check with envelopes the
// slice-1 verifier accepts, bucket eligibility, pause, unknown targets and
// a signed withdrawal.
func TestDataDeploymentRolloutAndCheck(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Data rollout").GetId()
	s := dataApp(t, srv, owner, org, newTrust(t))
	logo := dataResource(t, srv, s, "logo.png", "image/png", []byte("\x89PNG\r\n\x1a\nlogo bytes"))
	number, _ := signedData(t, srv, s, `{"banner.text":"Hello","maxItems":3}`,
		map[string]any{"flags": testFlagsJSON(), "resources": []any{map[string]any{"path": "img/logo.png", "artifactId": logo["id"]}}})

	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", s.token, map[string]any{"revisionNumber": number + 5, "channel": "staging", "maxBasisPoints": 100}); code != 400 {
		t.Fatalf("deploying a missing revision = %d %v", code, b)
	}
	_, draft := draftData(t, srv, s, `{}`, nil)
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", s.token, map[string]any{"revisionNumber": draft["number"], "channel": "staging", "maxBasisPoints": 100}); code != 400 {
		t.Fatalf("deploying an unsigned revision = %d %v", code, b)
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", s.token, map[string]any{"revisionNumber": number, "updateId": s.app, "channel": "staging", "maxBasisPoints": 100}); code != 400 {
		t.Fatalf("deploying a revision and an update at once = %d %v", code, b)
	}

	dep := createDataDeployment(t, srv, s, number, "staging", 10000)
	id := dep["id"].(string)
	if dep["track"] != "data" || dep["revisionNumber"] != float64(number) || dep["state"] != "approved" || dep["updateId"] != nil ||
		fmt.Sprint(dep["schema"]) != "map[major:1 name:home]" {
		t.Fatalf("data deployment = %v", dep)
	}
	// A code step type signed over a data step is refused.
	step, payload := prepare(t, srv, s, id, map[string]any{"action": "activate", "basisPoints": 5000})
	if _, err := signing.ParseDataDeployment(payload); err != nil {
		t.Fatalf("prepared step is not datadeploy.v1: %v", err)
	}
	if code, b := publish(t, srv, s, id, step, payload, s.keys.deploy); code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), "payload_type") {
		t.Fatalf("data step signed as deployment v1 = %d %v", code, b)
	}
	if code, b := publishData(t, srv, s, id, step, payload, s.keys.content); code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), "threshold") {
		t.Fatalf("data step signed with the content key = %d %v", code, b)
	}
	if code, b := publishData(t, srv, s, id, step, payload, s.keys.deploy); code != 200 || b["generation"] != float64(1) {
		t.Fatalf("publish 50%% = %d %v", code, b)
	}

	// Half the installations get the revision; answers are never cached.
	in, out := 0, 0
	for i := 0; i < 40; i++ {
		code, a, h := dataCheck(t, dl, dataCheckBody(s, "staging", fmt.Sprintf("install-data-%03d", i), 0))
		if code != 200 || h.Get("Cache-Control") != "no-store" {
			t.Fatalf("check = %d %v %v", code, a, h)
		}
		switch a["status"] {
		case "data_available":
			d, m := dataDeviceVerify(t, s, a, "staging", 0)
			if d.Generation != 1 || d.RolloutBasisPoints != 5000 || string(m.Config["banner.text"].Value) != `"Hello"` || len(m.Resources) != 1 {
				t.Fatalf("verified %+v %+v", d, m)
			}
			if !signing.Eligible(signing.Bucket(s.app, "staging", d.RolloutSeed, fmt.Sprintf("install-data-%03d", i)), 5000) {
				t.Fatalf("install-data-%03d got data outside its bucket", i)
			}
			in++
		case "no_update":
			out++
		default:
			t.Fatalf("check = %v", a)
		}
	}
	if in == 0 || out == 0 {
		t.Fatalf("50%% rollout gave %d in, %d out", in, out)
	}
	everyone := dataRollout(t, srv, s, id, 10000)
	if everyone["generation"] != float64(2) {
		t.Fatalf("100%% step = %v", everyone)
	}
	if _, a, _ := dataCheck(t, dl, dataCheckBody(s, "staging", "install-data-current", 2)); a["status"] != "no_update" {
		t.Fatalf("an installation at the latest generation = %v", a)
	}
	for name, body := range map[string]map[string]any{
		"unknown channel":      dataCheckBody(s, "beta", "install-data-x", 0),
		"another schema major": withSchema(dataCheckBody(s, "staging", "install-data-x", 0), "home", 2),
		"unknown schema":       withSchema(dataCheckBody(s, "staging", "install-data-x", 0), "promo", 1),
		"another platform":     with(dataCheckBody(s, "staging", "install-data-x", 0), "platform", "ios"),
		"production":           dataCheckBody(s, "production", "install-data-x", 0),
	} {
		if code, a, _ := dataCheck(t, dl, body); code != 200 || a["status"] != "no_update" {
			t.Errorf("%s = %d %v, want no_update", name, code, a)
		}
	}
	for name, body := range map[string]map[string]any{
		"protocol 2":       with(dataCheckBody(s, "staging", "install-data-x", 0), "protocol", 2),
		"a runtime ID":     with(dataCheckBody(s, "staging", "install-data-x", 0), "runtimeId", s.app),
		"a bad schema":     withSchema(dataCheckBody(s, "staging", "install-data-x", 0), "Home", 1),
		"flag attributes":  with(dataCheckBody(s, "staging", "install-data-x", 0), "attributes", map[string]any{"tier": "gold"}),
		"a missing schema": with(dataCheckBody(s, "staging", "install-data-x", 0), "schema", nil),
	} {
		if code, _, _ := dataCheck(t, dl, body); code != 400 {
			t.Errorf("check with %s = %d, want 400", name, code)
		}
	}

	// Paused: no new installations; withdrawn: everyone goes back to the defaults.
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/pause", s.token, nil); code != 200 || b["state"] != "paused" {
		t.Fatalf("pause = %d %v", code, b)
	}
	if _, a, _ := dataCheck(t, dl, dataCheckBody(s, "staging", "install-data-paused", 0)); a["status"] != "no_update" {
		t.Fatalf("check while paused = %v", a)
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/resume", s.token, nil); code != 200 || b["state"] != "active" {
		t.Fatalf("resume = %d %v", code, b)
	}
	step, payload = prepare(t, srv, s, id, map[string]any{"action": "withdraw"})
	if code, b := publishData(t, srv, s, id, step, payload, s.keys.deploy); code != 200 || b["action"] != "withdraw" {
		t.Fatalf("withdraw = %d %v", code, b)
	}
	_, a, _ := dataCheck(t, dl, dataCheckBody(s, "staging", "install-data-001", 2))
	if a["status"] != "withdrawn" || a["data"] != nil {
		t.Fatalf("check after withdrawal = %v", a)
	}
	root, _ := signing.ParseRoot(rootPayload(t, s.app, 1, yearFromNow(), s.keys))
	env, _ := signing.ParseEnvelope(mustJSON(t, a["deployment"]), signing.MaxDataDeployEnvelope)
	if w, err := signing.VerifyDataDeployment(root, env, timeNow()); err != nil || w.Action != signing.ActionWithdraw || w.Generation != 3 {
		t.Fatalf("withdrawal = %+v, %v", w, err)
	}
	if code, b := rest(t, srv, "GET", "/v1/apps/"+s.app+"/deployments/"+id, s.token, nil); code != 200 || b["state"] != "withdrawn" {
		t.Fatalf("deployment after withdrawal = %d %v", code, b)
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", s.token, map[string]any{"revisionNumber": number, "channel": "staging", "maxBasisPoints": 100}); code != 201 {
		t.Fatalf("redeploying the revision = %d %v", code, b)
	}
}

// TestDataGenerationRace publishes the same prepared step twice at once: the
// target's generation advances once and exactly one publish wins.
func TestDataGenerationRace(t *testing.T) {
	srv := customerServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Data race").GetId()
	s := dataApp(t, srv, owner, org, newTrust(t))
	number, _ := signedData(t, srv, s, `{}`, nil)
	id := createDataDeployment(t, srv, s, number, "staging", 10000)["id"].(string)
	step, payload := prepare(t, srv, s, id, map[string]any{"action": "activate", "basisPoints": 100})
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = publishData(t, srv, s, id, step, payload, s.keys.deploy)
		}()
	}
	wg.Wait()
	if !(codes[0] == 200 && codes[1] == 409 || codes[0] == 409 && codes[1] == 200) {
		t.Fatalf("concurrent publishes = %v, want one 200 and one 409", codes)
	}
	// A step prepared for one generation can't publish after another took it.
	other := createDataDeployment(t, srv, s, number, "staging", 10000)["id"].(string)
	stale, stalePayload := prepare(t, srv, s, id, map[string]any{"action": "activate", "basisPoints": 200})
	dataRollout(t, srv, s, other, 300)
	if code, b := publishData(t, srv, s, id, stale, stalePayload, s.keys.deploy); code != 409 {
		t.Fatalf("publishing a step another deployment replaced = %d %v", code, b)
	}
	if n := countInOrg(t, org, "SELECT generation::int FROM deployment_targets WHERE track = 'data'"); n != 2 {
		t.Fatalf("data target generation = %d, want 2", n)
	}
	if code, b := rest(t, srv, "GET", "/v1/apps/"+s.app+"/deployments/"+id, s.token, nil); code != 200 || b["state"] != "superseded" {
		t.Fatalf("first deployment = %d %v", code, b)
	}
}

// TestCodeAndDataTargetsDoNotInterfere deploys an update and a data revision
// to the same channel: each target keeps its own generation and active
// deployment, and withdrawing one leaves the other.
func TestCodeAndDataTargetsDoNotInterfere(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Code and data").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	s.token = mintToken(t, srv, owner, org, "apps:read", "deployments:write", "data:read", "data:write")
	if code, b := createSchema(t, srv, s, "home", 1, homeKeys); code != 201 {
		t.Fatalf("schema = %d %v", code, b)
	}
	number, _ := signedData(t, srv, s, `{"theme":"dark"}`, nil)

	code := createDeployment(t, srv, s, s.update, "staging", 10000)["id"].(string)
	if st := rollout(t, srv, s, code, 10000); st["generation"] != float64(1) {
		t.Fatalf("code step = %v", st)
	}
	data := createDataDeployment(t, srv, s, number, "staging", 10000)["id"].(string)
	if st := dataRollout(t, srv, s, data, 10000); st["generation"] != float64(1) {
		t.Fatalf("data step = %v", st)
	}
	if _, a, _ := check(t, dl, checkBody(s, "staging", "install-mixed-1", 0)); a["status"] != "update_available" {
		t.Fatalf("code check = %v", a)
	}
	if _, a, _ := dataCheck(t, dl, dataCheckBody(s, "staging", "install-mixed-1", 0)); a["status"] != "data_available" {
		t.Fatalf("data check = %v", a)
	}
	step, payload := prepare(t, srv, s, data, map[string]any{"action": "withdraw"})
	if c, b := publishData(t, srv, s, data, step, payload, s.keys.deploy); c != 200 || b["generation"] != float64(2) {
		t.Fatalf("data withdraw = %d %v", c, b)
	}
	if _, a, _ := check(t, dl, checkBody(s, "staging", "install-mixed-1", 0)); a["status"] != "update_available" {
		t.Fatalf("code check after the data withdrawal = %v", a)
	}
	if st := rollout(t, srv, s, code, 10000); st["generation"] != float64(2) {
		t.Fatalf("second code step = %v", st)
	}
	if c, b := rest(t, srv, "GET", "/v1/apps/"+s.app+"/deployments/"+code, s.token, nil); c != 200 || b["state"] != "active" || b["track"] != "code" {
		t.Fatalf("code deployment = %d %v", c, b)
	}
	if c, b := rest(t, srv, "GET", "/v1/apps/"+s.app+"/deployments", s.token, nil); c != 200 || len(b["deployments"].([]any)) != 2 {
		t.Fatalf("deployment list = %d %v", c, b)
	}
	_, err := deploymentClient(srv, owner).SetDeploymentGuardrail(context.Background(), req(&customerv1.SetDeploymentGuardrailRequest{OrganizationId: org, AppId: s.app,
		DeploymentId: data, Guardrail: &customerv1.Guardrail{MaxRollbackBasisPoints: 500}}))
	wantCode(t, "a guardrail on a data deployment", err, connect.CodeInvalidArgument)
}
